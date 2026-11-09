package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"asx/internal/model"
	"asx/internal/readview"
	"asx/internal/service"
	"asx/internal/store"
)

func read(ctx context.Context, w io.Writer, s *service.Sessions, o options) error {
	keys := make([]model.SessionKey, len(o.args))
	offsets := make([]int, len(o.args))
	largest := -1
	// Parse all references before querying. Every relative reference is then
	// resolved against the same list page, even if capture changes its order.
	for i, ref := range o.args {
		n, isLatest, err := parseLatest(ref)
		if err != nil {
			return err
		}
		offsets[i] = -1
		if isLatest {
			offsets[i] = n
			largest = max(largest, n)
		} else {
			key, err := parseReference(ref)
			if err != nil {
				return err
			}
			keys[i] = key
		}
	}
	if largest >= 0 {
		page, err := s.List(ctx, store.SessionQuery{Filter: o.filter, Limit: largest + 1})
		if err != nil {
			return err
		}
		for i, n := range offsets {
			if n < 0 {
				continue
			}
			if n >= len(page.Sessions) {
				return fmt.Errorf("%s: %w", o.args[i], store.ErrNotFound)
			}
			keys[i] = page.Sessions[n].Session.Key
		}
	}

	return readview.Write(ctx, w, s, keys, o.readOptions)
}

// maxLatest bounds latest~N to one session page.
const maxLatest = store.MaxPageSize - 1

// parseLatest accepts latest (the most recently active matching session) and
// latest~N (the N-th before it). Run inside an agent, latest is usually that
// agent's own live session, so the previous one is latest~1.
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

// parseReference preserves slashes in provider-native subagent IDs.
func parseReference(ref string) (model.SessionKey, error) {
	agent, id, ok := strings.Cut(ref, "/")
	if !ok || agent == "" || id == "" {
		return model.SessionKey{}, fmt.Errorf("expected agent/ID reference")
	}
	return model.SessionKey{Agent: model.Agent(agent), NativeID: id}, nil
}
