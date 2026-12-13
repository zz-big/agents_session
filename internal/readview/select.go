package readview

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"

	"asx/internal/export"
	"asx/internal/model"
	"asx/internal/store"
)

func kinds(o Options) []model.ItemKind {
	if o.Full {
		return nil
	}
	out := []model.ItemKind{model.ItemUserMessage, model.ItemAssistantMessage}
	if o.Tools {
		out = append(out, model.ItemToolCall)
	}
	return out
}

func query(key model.SessionKey, o Options) store.ItemQuery {
	q := store.ItemQuery{Session: key, Kinds: kinds(o), Backward: true, BeforeTurn: o.Before}
	if o.Turn >= 0 {
		end := o.Turn + 1
		q.FromTurn, q.BeforeTurn = o.Turn, &end
	}
	return q
}
func selectedTurns(d store.SessionDetail, o Options) ([]model.Turn, error) {
	if o.Turn < 0 {
		if o.Before == nil {
			return d.Turns, nil
		}
		var out []model.Turn
		for _, t := range d.Turns {
			if t.Seq < *o.Before {
				out = append(out, t)
			}
		}
		return out, nil
	}
	for _, t := range d.Turns {
		if t.Seq == o.Turn {
			return []model.Turn{t}, nil
		}
	}
	return nil, fmt.Errorf("turn %d: %w", o.Turn, store.ErrNotFound)
}

func collect(ctx context.Context, r Reader, key model.SessionKey, o Options) (selection, error) {
	d, err := r.Get(ctx, key)
	if err != nil {
		return selection{}, err
	}
	turns, err := selectedTurns(d, o)
	if err != nil {
		return selection{}, err
	}
	out := selection{detail: d}
	window := turnWindow{budget: o.SessionBytes}
	next := len(turns) - 1
	var active *turnView
	var reply *export.Entry
	full := false
	finish := func() {
		if active == nil {
			return
		}
		slices.Reverse(active.Items)
		if reply != nil {
			item, c := prepareItem(*reply, key, o)
			at := sort.Search(len(active.Items), func(i int) bool { return active.Items[i].Seq > item.Seq })
			active.Items = slices.Insert(active.Items, at, item)
			active.cost += item.cost()
			merge(active.counts, c)
			reply = nil
		}
		if !window.add(*active) {
			full = true
			out.omitted = &Omission{First: turns[0].Seq, Last: active.Seq, Count: next + 2}
			out.omitted.ReadCommand = olderCommand(key, window.oldest(), o)
		}
		active = nil
	}
	reach := func(seq int) {
		for !full && next >= 0 && turns[next].Seq >= seq {
			finish()
			if full {
				return
			}
			t := prepareTurn(turns[next], o)
			active = &t
			next--
		}
	}
	q := query(key, o)
	for !full {
		page, err := r.Items(ctx, q)
		if err != nil {
			return selection{}, err
		}
		entries := export.Entries(page)
		for i := len(entries) - 1; i >= 0 && !full; i-- {
			if err := ctx.Err(); err != nil {
				return selection{}, err
			}
			e := entries[i]
			if active == nil || active.Seq > e.TurnSeq {
				reach(e.TurnSeq)
			}
			if full || active == nil || active.Seq != e.TurnSeq {
				continue
			}
			if e.Kind == string(model.ItemAssistantMessage) {
				active.NoReply = false
				if !o.AllReplies {
					if reply == nil {
						v := e
						reply = &v
					}
					continue
				}
			}
			item, c := prepareItem(e, key, o)
			active.Items = append(active.Items, item)
			active.cost += item.cost()
			merge(active.counts, c)
		}
		if page.Next == "" {
			break
		}
		q.Cursor = page.Next
	}
	reach(math.MinInt)
	finish()
	out.turns = window.ordered()
	after, err := r.Get(ctx, key)
	if errors.Is(err, store.ErrNotFound) {
		out.changed = true
		return out, nil
	}
	if err != nil {
		return selection{}, err
	}
	out.changed = !reflect.DeepEqual(d, after)
	return out, nil
}
