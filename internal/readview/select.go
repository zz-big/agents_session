package readview

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"

	"asx/internal/model"
	"asx/internal/readmodel"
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
	return nil, NotFound(fmt.Sprintf("turn %d", o.Turn))
}

type collector struct {
	key     model.SessionKey
	o       Options
	turns   []model.Turn
	next    int
	active  *turnView
	reply   *readmodel.Entry
	window  turnWindow
	omitted *Omission
}

func newCollector(key model.SessionKey, turns []model.Turn, o Options) *collector {
	return &collector{key: key, o: o, turns: turns, next: len(turns) - 1, window: turnWindow{budget: o.SessionBytes}}
}

func (c *collector) full() bool { return c.omitted != nil }

func (c *collector) add(e readmodel.Entry) {
	if c.active == nil || c.active.Seq > e.TurnSeq {
		c.openThrough(e.TurnSeq)
	}
	if c.full() || c.active == nil || c.active.Seq != e.TurnSeq {
		return
	}
	if e.Kind == string(model.ItemAssistantMessage) {
		c.active.NoReply = false
		if !c.o.AllReplies {
			if c.reply == nil {
				c.reply = &e
			}
			return
		}
	}
	c.insertItem(c.active, len(c.active.Items), e)
}

func (c *collector) openThrough(seq int) {
	for !c.full() && c.next >= 0 && c.turns[c.next].Seq >= seq {
		c.closeActive()
		if c.full() {
			return
		}
		t := prepareTurn(c.turns[c.next], c.o)
		c.active = &t
		c.next--
	}
}

func (c *collector) closeActive() {
	t := c.active
	if t == nil {
		return
	}
	c.active = nil
	slices.Reverse(t.Items)
	if c.reply != nil {
		at := sort.Search(len(t.Items), func(i int) bool { return t.Items[i].Seq > c.reply.Seq })
		c.insertItem(t, at, *c.reply)
		c.reply = nil
	}
	if c.window.add(*t) {
		return
	}
	activeIndex := c.next + 1
	c.omitted = &Omission{First: c.turns[0].Seq, Last: t.Seq, Count: activeIndex + 1, ReadCommand: olderCommand(c.key, c.window.oldest(), c.o)}
}

func (c *collector) insertItem(t *turnView, at int, e readmodel.Entry) {
	item, counts := prepareItem(e, c.key, c.o)
	t.Items = slices.Insert(t.Items, at, item)
	t.cost += item.cost()
	merge(t.counts, counts)
}

func (c *collector) finish() {
	c.openThrough(math.MinInt)
	c.closeActive()
}

func collect(ctx context.Context, r readmodel.Source, key model.SessionKey, o Options) (selection, error) {
	d, err := r.GetSession(ctx, key)
	if err != nil {
		return selection{}, err
	}
	turns, err := selectedTurns(d, o)
	if err != nil {
		return selection{}, err
	}
	c := newCollector(key, turns, o)
	q := query(key, o)
	for !c.full() {
		page, err := r.ListItems(ctx, q)
		if err != nil {
			return selection{}, err
		}
		entries := readmodel.Entries(page)
		for i := len(entries) - 1; i >= 0 && !c.full(); i-- {
			if err := ctx.Err(); err != nil {
				return selection{}, err
			}
			c.add(entries[i])
		}
		if page.Next == "" {
			break
		}
		q.Cursor = page.Next
	}
	c.finish()
	changed, err := changedSince(ctx, r, key, d)
	if err != nil {
		return selection{}, err
	}
	return selection{detail: d, turns: c.window.ordered(), omitted: c.omitted, changed: changed}, nil
}
