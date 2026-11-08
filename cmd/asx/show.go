package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"time"

	"asx/internal/export"
	"asx/internal/model"
	"asx/internal/service"
	"asx/internal/store"
)

// fieldTotal follows store.StatsRow per field: Known sums the value over the
// turns that carry it, UnknownTurns counts the selected turns with no usage
// row carrying it. Known is null when no turn carries the value, so a missing
// turn is never hidden inside a total that looks complete.
type fieldTotal[T int64 | float64] struct {
	Known        *T  `json:"known"`
	UnknownTurns int `json:"unknown_turns"`
}
type usageTotals struct {
	Input      fieldTotal[int64]   `json:"input_tokens"`
	Output     fieldTotal[int64]   `json:"output_tokens"`
	CacheRead  fieldTotal[int64]   `json:"cache_read"`
	CacheWrite fieldTotal[int64]   `json:"cache_write"`
	Cost       fieldTotal[float64] `json:"cost_usd"`
}

func totalOf[T int64 | float64](turns []model.Turn, rows []model.Usage, get func(model.Usage) *T) fieldTotal[T] {
	carried := map[int]bool{}
	var sum T
	for _, u := range rows {
		if v := get(u); v != nil {
			sum += *v
			carried[u.TurnSeq] = true
		}
	}
	out := fieldTotal[T]{}
	for _, t := range turns {
		if !carried[t.Seq] {
			out.UnknownTurns++
		}
	}
	if len(carried) > 0 {
		out.Known = &sum
	}
	return out
}
func totals(d store.SessionDetail) usageTotals {
	return usageTotals{
		Input:      totalOf(d.Turns, d.Usage, func(u model.Usage) *int64 { return u.InputTokens }),
		Output:     totalOf(d.Turns, d.Usage, func(u model.Usage) *int64 { return u.OutputTokens }),
		CacheRead:  totalOf(d.Turns, d.Usage, func(u model.Usage) *int64 { return u.CacheRead }),
		CacheWrite: totalOf(d.Turns, d.Usage, func(u model.Usage) *int64 { return u.CacheWrite }),
		Cost:       totalOf(d.Turns, d.Usage, func(u model.Usage) *float64 { return u.CostUSD }),
	}
}
func selectTurn(d store.SessionDetail, seq int) (store.SessionDetail, error) {
	if seq < 0 {
		return d, nil
	}
	selected := store.SessionDetail{Session: d.Session, Title: d.Title}
	for _, t := range d.Turns {
		if t.Seq == seq {
			selected.Turns = append(selected.Turns, t)
		}
	}
	if len(selected.Turns) == 0 {
		return selected, fmt.Errorf("turn %d: %w", seq, store.ErrNotFound)
	}
	for _, u := range d.Usage {
		if u.TurnSeq == seq {
			selected.Usage = append(selected.Usage, u)
		}
	}
	return selected, nil
}

type showHeader struct {
	export.Header
	Totals usageTotals `json:"totals"`
}

// show preflights the selected turn and first item page before emitting
// output, then walks the pages; rendering belongs to the showView.
func show(ctx context.Context, w io.Writer, s *service.Sessions, o options, loc *time.Location) error {
	detail, err := s.Get(ctx, o.key())
	if err != nil {
		return err
	}
	detail, err = selectTurn(detail, o.turn)
	if err != nil {
		return err
	}
	q := store.ItemQuery{Session: o.key(), FromTurn: max(0, o.turn), Limit: o.limit}
	page, err := s.Items(ctx, q)
	if err != nil {
		return err
	}
	header := showHeader{Header: export.Describe(detail), Totals: totals(detail)}
	var view showView = &showText{w: w, loc: loc, full: o.full, turns: header.Turns}
	if o.json {
		view = &showJSON{w: w}
	}
	if err = view.header(header); err != nil {
		return err
	}
	err = export.Walk(ctx, q, page, s.Items, flushOf(w), func(e export.Entry) error {
		if o.turn >= 0 && e.TurnSeq > o.turn {
			return export.Stop
		}
		return view.entry(showEntry(e, o.full))
	})
	if err != nil {
		return err
	}
	return view.end()
}

// showView renders one output format of show. Every method returns the first
// write error so the walk stops instead of reading the remaining pages.
type showView interface {
	header(showHeader) error
	entry(export.Entry) error
	end() error
}

type showJSON struct {
	w     io.Writer
	first bool
}

func (v *showJSON) header(h showHeader) error {
	data, err := json.Marshal(h)
	if err != nil {
		return err
	}
	if _, err = v.w.Write(data[:len(data)-1]); err != nil {
		return err
	}
	v.first = true
	_, err = io.WriteString(v.w, `,"items":[`)
	return err
}
func (v *showJSON) entry(e export.Entry) error {
	if !v.first {
		if _, err := io.WriteString(v.w, ","); err != nil {
			return err
		}
	}
	v.first = false
	return writeJSON(v.w, e)
}
func (v *showJSON) end() error {
	_, err := io.WriteString(v.w, "],\"next\":null}\n")
	return err
}

type showText struct {
	w        io.Writer
	loc      *time.Location
	full     bool
	turns    []export.Turn
	nextTurn int
}

func (v *showText) printf(format string, a ...any) error {
	_, err := fmt.Fprintf(v.w, format, a...)
	return err
}
func (v *showText) header(h showHeader) error {
	title := "untitled"
	if h.Session.Title != nil {
		title = *h.Session.Title
	}
	t := h.Totals
	return v.printf("%s/%s  %s\nrepo=%s branch=%s started=%s last_active=%s\ninput=%s output=%s cache_read=%s cache_write=%s cost_usd=%s\n",
		h.Session.Agent, h.Session.SessionID, clipLine(title, 160), display(h.Session.Repo), display(h.Session.Branch),
		localTime(h.Session.StartedAt, v.loc), localTime(h.Session.LastActiveAt, v.loc),
		totalText(t.Input), totalText(t.Output), totalText(t.CacheRead), totalText(t.CacheWrite), totalText(t.Cost))
}

// totalText shows a known subtotal with how many turns it misses.
func totalText[T int64 | float64](f fieldTotal[T]) string {
	s := display(f.Known)
	if f.Known != nil && f.UnknownTurns > 0 {
		s += fmt.Sprintf(" (%d turns unknown)", f.UnknownTurns)
	}
	return s
}
func (v *showText) turnsThrough(seq int) error {
	for v.nextTurn < len(v.turns) && v.turns[v.nextTurn].Seq <= seq {
		t := v.turns[v.nextTurn]
		if err := v.printf("Turn %d  model=%s end=%s started=%s ended=%s\n", t.Seq, display(t.Model), display(t.End), localTime(t.StartedAt, v.loc), localTime(t.EndedAt, v.loc)); err != nil {
			return err
		}
		v.nextTurn++
	}
	return nil
}
func (v *showText) entry(e export.Entry) error {
	if err := v.turnsThrough(e.TurnSeq); err != nil {
		return err
	}
	if err := v.printf("  [%d:%d] %s ", e.TurnSeq, e.Seq, e.Kind); err != nil {
		return err
	}
	switch c := e.ToolCall; {
	case c != nil:
		if err := v.printf("%s %s [%s]\n", c.Name, clipLine(display(c.ArgSummary), 160), toolState(c.OK)); err != nil {
			return err
		}
		if v.full && e.Text != nil {
			return v.printf("%s\n", *e.Text)
		}
		return nil
	case e.Collapsed:
		return v.printf("<%d bytes>\n", e.Bytes)
	case e.Text == nil:
		return v.printf("unknown <%d bytes>\n", e.Bytes)
	case v.full:
		return v.printf("%s\n", *e.Text)
	default:
		return v.printf("%s\n", clipLine(*e.Text, 160))
	}
}
func (v *showText) end() error { return v.turnsThrough(math.MaxInt) }

func showEntry(e export.Entry, full bool) export.Entry {
	if full {
		return e
	}
	switch e.Kind {
	case string(model.ItemReasoning), string(model.ItemToolResult):
		e.Text = nil
		e.Collapsed = true
	case string(model.ItemToolCall):
		if c := e.ToolCall; c != nil {
			text := c.Name
			if c.ArgSummary != nil {
				text += " " + *c.ArgSummary
			}
			e.Text = &text
		}
	}
	return e
}
