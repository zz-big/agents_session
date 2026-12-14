package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"asx/internal/config"
	"asx/internal/model"
	"asx/internal/service"
	"asx/internal/store"
)

func read(ctx context.Context, w io.Writer, cfg config.Config, o options, d dependencies) error {
	return withMachines(cfg, o, d, func(m opened) error {
		placed, err := place(ctx, m, o, d)
		if err != nil {
			return err
		}
		return service.ReadEverywhere(ctx, w, placed.Machines, placed.Sessions, o.readOptions)
	})
}

func checkReference(ref string) error {
	if _, isLatest, err := parseLatest(ref); err != nil || isLatest {
		return err
	}
	_, err := parseReference(ref)
	return err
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
