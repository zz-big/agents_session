package readview

import (
	"bufio"
	"context"
	"errors"
	"io"
	"reflect"

	"asx/internal/export"
	"asx/internal/model"
	"asx/internal/store"
)

// Write owns neither r nor w. It validates options before reading, flushes each
// session before reading the next, and returns cancellation/read/write errors.
// Window reads retry once before output; full reads stream without retry.
func Write(ctx context.Context, w io.Writer, r Reader, keys []model.SessionKey, o Options) (err error) {
	if o.Turn < -1 || o.Full && o.Turn < 0 || o.ItemBytes < 0 || o.SessionBytes < 0 {
		return errors.New("readview: invalid options")
	}
	if o.ItemBytes == 0 {
		o.ItemBytes = DefaultItemBytes
	}
	if o.SessionBytes == 0 {
		o.SessionBytes = DefaultSessionBytes
	}
	out := bufio.NewWriter(w)
	defer func() { err = errors.Join(err, out.Flush(), ctx.Err()) }()
	if err = ctx.Err(); err != nil {
		return err
	}
	started := false
	startSession := func() error {
		if !o.JSON {
			return nil
		}
		if !started {
			_, err = io.WriteString(out, `{"sessions":[`)
			started = true
		} else {
			_, err = io.WriteString(out, ",")
		}
		return err
	}
	seen := map[model.SessionKey]bool{}
	for _, key := range keys {
		if err = ctx.Err(); err != nil {
			return err
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if o.Full {
			err = stream(ctx, out, r, key, o, startSession)
		} else {
			var selected selection
			selected, err = collect(ctx, r, key, o)
			if err != nil {
				return err
			}
			if selected.changed {
				selected, err = collect(ctx, r, key, o)
				if err != nil {
					return err
				}
				selected.changed = true
			}
			if err = ctx.Err(); err != nil {
				return err
			}
			if err = startSession(); err != nil {
				return err
			}
			err = writeWindow(ctx, out, selected, o)
		}
		if err != nil {
			return err
		}
		if err = out.Flush(); err != nil {
			return err
		}
	}
	if o.JSON {
		if !started {
			if _, err = io.WriteString(out, `{"sessions":[`); err != nil {
				return err
			}
		}
		_, err = io.WriteString(out, "],\"next\":null}\n")
	}
	return err
}
func stream(ctx context.Context, out *bufio.Writer, r Reader, key model.SessionKey, o Options, start func() error) error {
	before, err := r.Get(ctx, key)
	if err != nil {
		return err
	}
	turns, err := selectedTurns(before, o)
	if err != nil {
		return err
	}
	q := query(key, o)
	page, err := r.Items(ctx, q)
	if err != nil {
		return err
	}
	header, counts := prepareHeader(before, o)
	turn := prepareTurn(turns[0], o)
	merge(counts, turn.counts)
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = start(); err != nil {
		return err
	}
	v := renderer{w: out, json: o.JSON}
	if err = v.begin(header, nil); err != nil {
		return err
	}
	if err = v.beginTurn(turn.Turn); err != nil {
		return err
	}
	err = export.Walk(ctx, q, page, r.Items, out.Flush, func(e export.Entry) error {
		if e.TurnSeq > o.Turn {
			return export.Stop
		}
		if e.Kind == string(model.ItemAssistantMessage) {
			turn.NoReply = false
		}
		item, c := prepareItem(e, key, o)
		if err := v.item(item); err != nil {
			return err
		}
		merge(counts, c)
		return nil
	})
	if err != nil {
		return err
	}
	after, err := r.Get(ctx, key)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	changed := errors.Is(err, store.ErrNotFound) || !reflect.DeepEqual(before, after)
	if err = v.endTurn(turn.NoReply); err != nil {
		return err
	}
	return v.end(changed, counts)
}
