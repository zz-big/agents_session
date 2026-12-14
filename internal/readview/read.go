package readview

import (
	"bufio"
	"context"
	"errors"
	"io"
	"reflect"

	"asx/internal/model"
	"asx/internal/readmodel"
	"asx/internal/store"
)

func Write(ctx context.Context, w io.Writer, r readmodel.Source, keys []model.SessionKey, o Options) (err error) {
	if o.Turn < -1 || o.Full && o.Turn < 0 || o.Turn >= 0 && o.Before != nil || o.ItemBytes < 0 || o.SessionBytes < 0 {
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
func stream(ctx context.Context, out *bufio.Writer, r readmodel.Source, key model.SessionKey, o Options, start func() error) error {
	before, err := r.GetSession(ctx, key)
	if err != nil {
		return err
	}
	turns, err := selectedTurns(before, o)
	if err != nil {
		return err
	}
	q := query(key, o)
	q.Backward = false
	page, err := r.ListItems(ctx, q)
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
	err = readmodel.Walk(ctx, q, page, r.ListItems, out.Flush, func(e readmodel.Entry) error {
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
	changed, err := changedSince(ctx, r, key, before)
	if err != nil {
		return err
	}
	if err = v.endTurn(turn.NoReply); err != nil {
		return err
	}
	return v.end(changed, counts)
}

func changedSince(ctx context.Context, r readmodel.Source, key model.SessionKey, before store.SessionDetail) (bool, error) {
	after, err := r.GetSession(ctx, key)
	if errors.Is(err, store.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return !reflect.DeepEqual(before, after), nil
}
