package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"asx/internal/config"
	"asx/internal/model"
	"asx/internal/readview"
	"asx/internal/service"
	"asx/internal/store"
)

func read(ctx context.Context, w io.Writer, cfg config.Config, o options, d dependencies) error {
	machines, placed, closeFn, err := placeRefs(ctx, cfg, o, d)
	if err != nil {
		return err
	}
	return errors.Join(service.ReadEverywhere(ctx, w, machines, placed, o.readOptions), closeFn())
}

func resolve(ctx context.Context, s *service.Sessions, refs []string, filter store.SessionFilter) ([]model.SessionKey, error) {
	keys := make([]model.SessionKey, len(refs))
	offsets := make([]int, len(refs))
	largest := -1
	for i, ref := range refs {
		n, isLatest, err := parseLatest(ref)
		if err != nil {
			return nil, err
		}
		offsets[i] = -1
		if isLatest {
			offsets[i] = n
			largest = max(largest, n)
		} else {
			key, err := parseReference(ref)
			if err != nil {
				return nil, err
			}
			keys[i] = key
		}
	}
	if largest >= 0 {
		page, err := s.List(ctx, store.SessionQuery{Filter: filter, Limit: largest + 1})
		if err != nil {
			return nil, err
		}
		for i, n := range offsets {
			if n < 0 {
				continue
			}
			if n >= len(page.Sessions) {
				return nil, readview.NotFound("session " + refs[i])
			}
			keys[i] = page.Sessions[n].Session.Key
		}
	}
	return keys, nil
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
