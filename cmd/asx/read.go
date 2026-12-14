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
	replies, before := "", -1
	fs.Var(oneOf(&replies, "final", "final", "all"), "replies", "final or all")
	fs.Var(atLeast(&o.read.ItemBytes, readview.DefaultItemBytes, 1), "item-bytes", "body byte limit per item")
	fs.Var(atLeast(&o.read.SessionBytes, readview.DefaultSessionBytes, 1), "session-bytes", fmt.Sprintf("body bytes plus %d per turn", readview.TurnCost))
	fs.BoolVar(&o.read.Full, "full", false, "show stored reasoning and tool result bodies")
	fs.Var(atLeast(&o.read.Turn, -1, 0), "turn", "one turn sequence")
	fs.Var(atLeast(&before, -1, 0), "before", "only turns before this sequence; the window ends there")
	return func() error {
		c.redactErrors = !o.read.Raw
		if err := checkReferences(c, len(c.args) > 0); err != nil {
			return err
		}
		switch {
		case o.read.Turn >= 0 && before >= 0:
			return errors.New("--turn and --before cannot be combined")
		case o.read.Full && o.read.Turn < 0:
			return errors.New("--full requires --turn")
		case before >= 0:
			o.read.Before = &before
		}
		o.read.JSON = c.json
		o.read.AllReplies = replies == "all"
		return o.query.parse(loc, true)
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
