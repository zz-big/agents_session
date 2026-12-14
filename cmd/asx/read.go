package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"asx/internal/config"
	"asx/internal/model"
	"asx/internal/readview"
	"asx/internal/service"
	"asx/internal/store"
)

type readOptions struct {
	query
	read readview.Options
}

func bindRead(fs *flag.FlagSet, o *readOptions, c *common, loc *time.Location) func() error {
	o.query.bind(fs, "latest means the latest session under the current working directory", "latest counts across this machine and every machine from asx remote")
	fs.BoolVar(&o.read.Raw, "raw", false, "disable redaction")
	fs.BoolVar(&o.read.Tools, "tools", false, "include tool calls, never tool result bodies")
	replies := fs.String("replies", "final", "final or all")
	fs.IntVar(&o.read.ItemBytes, "item-bytes", readview.DefaultItemBytes, "body byte limit per item")
	fs.IntVar(&o.read.SessionBytes, "session-bytes", readview.DefaultSessionBytes, fmt.Sprintf("body bytes plus %d per turn", readview.TurnCost))
	fs.BoolVar(&o.read.Full, "full", false, "show stored reasoning and tool result bodies")
	fs.IntVar(&o.read.Turn, "turn", -1, "one turn sequence")
	before := fs.Int("before", -1, "only turns before this sequence; the window ends there")
	return func() error {
		c.redactErrors = !o.read.Raw
		if err := checkReferences(c, len(c.args) > 0); err != nil {
			return err
		}
		turnSet, beforeSet := given(fs, "turn"), given(fs, "before")
		if turnSet && o.read.Turn < 0 {
			return errors.New("turn must be non-negative")
		}
		if beforeSet && *before < 0 {
			return errors.New("before must be non-negative")
		}
		if turnSet && beforeSet {
			return errors.New("--turn and --before cannot be combined")
		}
		if err := o.query.parse(loc, true); err != nil {
			return err
		}
		if *replies != "final" && *replies != "all" {
			return errors.New("replies must be final or all")
		}
		if o.read.Full && !turnSet {
			return errors.New("--full requires --turn")
		}
		if o.read.ItemBytes <= 0 || o.read.SessionBytes <= 0 {
			return errors.New("byte limits must be positive")
		}
		if beforeSet {
			o.read.Before = before
		}
		o.read.JSON = c.json
		o.read.AllReplies = *replies == "all"
		return nil
	}
}

func read(ctx context.Context, w io.Writer, cfg config.Config, c common, o readOptions, d dependencies) error {
	return withMachines(cfg, o.query, d, func(m opened) error {
		placed, err := place(ctx, m, c.args, d)
		if err != nil {
			return err
		}
		return service.ReadEverywhere(ctx, w, placed.Machines, placed.Sessions, o.read)
	})
}

const maxLatest = store.MaxPageSize - 1

func parseLatest(ref string) (n int, isLatest bool, err error) {
	if ref == "latest" {
		return 0, true, nil
	}
	rest, ok := strings.CutPrefix(ref, "latest~")
	if !ok {
		return 0, false, nil
	}
	n, err = strconv.Atoi(rest)
	if err != nil || n < 0 || n > maxLatest || strconv.Itoa(n) != rest {
		return 0, true, fmt.Errorf("%q: expected latest~N with 0 <= N <= %d", ref, maxLatest)
	}
	return n, true, nil
}

func parseReference(ref string) (model.SessionKey, error) {
	agent, id, ok := strings.Cut(ref, "/")
	if !ok || agent == "" || id == "" {
		return model.SessionKey{}, fmt.Errorf("expected agent/ID reference")
	}
	return model.SessionKey{Agent: model.Agent(agent), NativeID: id}, nil
}
