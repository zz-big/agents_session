package readview

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"asx/internal/export"
	"asx/internal/model"
	"asx/internal/store"
)

func query(key model.SessionKey, o Options) store.ItemQuery {
	q := store.ItemQuery{Session: key, FromTurn: max(0, o.Turn), Kinds: []model.ItemKind{model.ItemUserMessage, model.ItemAssistantMessage}}
	if o.Full {
		q.Kinds = nil
	} else if o.Tools {
		q.Kinds = append(q.Kinds, model.ItemToolCall)
	}
	return q
}
func selectedTurns(d store.SessionDetail, o Options) ([]model.Turn, error) {
	if o.Turn < 0 {
		return d.Turns, nil
	}
	for _, t := range d.Turns {
		if t.Seq == o.Turn {
			return []model.Turn{t}, nil
		}
	}
	return nil, fmt.Errorf("turn %d: %w", o.Turn, store.ErrNotFound)
}

// collect keeps a suffix of whole turns. Dropped entries are cleared so their
// text and match counters are not retained by the queue's backing array.
func collect(ctx context.Context, r Reader, key model.SessionKey, o Options) (selection, error) {
	d, err := r.Get(ctx, key)
	if err != nil {
		return selection{}, err
	}
	turns, err := selectedTurns(d, o)
	if err != nil {
		return selection{}, err
	}
	q := query(key, o)
	page, err := r.Items(ctx, q)
	if err != nil {
		return selection{}, err
	}
	out := selection{detail: d}
	index := 0
	window := turnWindow{budget: o.SessionBytes}
	var active *turnView
	var pending *export.Entry
	push := func() {
		if active == nil {
			return
		}
		if pending != nil {
			item, c := prepareItem(*pending, key, o)
			active.Items = append(active.Items, item)
			if item.Text != nil {
				active.cost += len(*item.Text)
			}
			merge(active.counts, c)
			pending = nil
		}
		window.add(*active)
		active = nil
	}
	advance := func(seq int) {
		for index < len(turns) && turns[index].Seq <= seq {
			push()
			t := prepareTurn(turns[index], o)
			active = &t
			index++
		}
	}
	err = export.Walk(ctx, q, page, r.Items, func() error { return nil }, func(e export.Entry) error {
		if o.Turn >= 0 && e.TurnSeq > o.Turn {
			return export.Stop
		}
		if active == nil || active.Seq < e.TurnSeq {
			advance(e.TurnSeq)
		}
		if active == nil || active.Seq != e.TurnSeq {
			return nil
		}
		if e.Kind == string(model.ItemAssistantMessage) {
			active.NoReply = false
			if !o.AllReplies {
				v := e
				pending = &v
				return nil
			}
		}
		item, c := prepareItem(e, key, o)
		active.Items = append(active.Items, item)
		if item.Text != nil {
			active.cost += len(*item.Text)
		}
		merge(active.counts, c)
		return nil
	})
	if err != nil {
		return selection{}, err
	}
	for index < len(turns) {
		advance(turns[index].Seq)
	}
	push()
	out.turns, out.omitted = window.turns, window.omitted
	if out.omitted != nil {
		args := []string{"asx", "read", string(key.Agent) + "/" + key.NativeID, "--session-bytes", fmt.Sprint(window.total), "--item-bytes", fmt.Sprint(o.ItemBytes)}
		if o.Raw {
			args = append(args, "--raw")
		}
		if o.Tools {
			args = append(args, "--tools")
		}
		if o.AllReplies {
			args = append(args, "--replies", "all")
		}
		out.omitted.ReadCommand = safeCommand(args, o.Raw)
	}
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
