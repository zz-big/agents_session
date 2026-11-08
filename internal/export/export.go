// Package export formats stored sessions as portable Markdown or JSON.
package export

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/store"
)

type Format string

const (
	Markdown Format = "markdown"
	JSON     Format = "json"
)

// Write reads metadata once and streams stored item pages to w. Metadata grows
// with turns/usage; body memory is one page (which may contain an oversized item).
// Unknown session/format/initial read errors produce no output. A write failure
// stops reading at the next page boundary; later failures may leave a partial
// document. It never reads agent files or owns/closes w.
func Write(ctx context.Context, w io.Writer, r store.Reader, key model.SessionKey, f Format) (err error) {
	if f != Markdown && f != JSON {
		return fmt.Errorf("export: format %q: %w", f, errors.ErrUnsupported)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	detail, err := r.GetSession(ctx, key)
	if err != nil {
		return err
	}
	q := store.ItemQuery{Session: key, Limit: store.DefaultPageSize}
	page, err := r.ListItems(ctx, q)
	if err != nil {
		return err
	}
	out := bufio.NewWriter(w)
	defer func() { flushErr := out.Flush(); err = errors.Join(err, flushErr, ctx.Err()) }()
	var doc document = &jsonDocument{w: out}
	if f == Markdown {
		doc = &markdownDocument{w: out}
	}
	if err = doc.begin(Describe(detail)); err != nil {
		return err
	}
	if err = Walk(ctx, q, page, r.ListItems, out.Flush, doc.entry); err != nil {
		return err
	}
	return doc.end()
}

// document renders one export format; Write owns reading, paging and errors.
type document interface {
	begin(Header) error
	entry(Entry) error
	end() error
}

type jsonDocument struct {
	w     io.Writer
	first bool
}

func (d *jsonDocument) begin(h Header) error {
	data, err := json.Marshal(h)
	if err != nil {
		return err
	}
	if _, err = d.w.Write(data[:len(data)-1]); err != nil {
		return err
	}
	d.first = true
	_, err = io.WriteString(d.w, `,"items":[`)
	return err
}
func (d *jsonDocument) entry(e Entry) error {
	if !d.first {
		if _, err := io.WriteString(d.w, ","); err != nil {
			return err
		}
	}
	d.first = false
	return json.NewEncoder(d.w).Encode(e)
}
func (d *jsonDocument) end() error {
	_, err := io.WriteString(d.w, "],\"next\":null}\n")
	return err
}

type markdownDocument struct {
	w        io.Writer
	h        Header
	nextTurn int
}

// printf keeps the first write error so a failed output is reported, and the
// walk stops, instead of being discarded by fmt.
func printf(w io.Writer, format string, a ...any) error {
	_, err := fmt.Fprintf(w, format, a...)
	return err
}
func (d *markdownDocument) begin(h Header) error {
	d.h = h
	title := "Untitled"
	if h.Session.Title != nil {
		title = *h.Session.Title
	}
	if err := printf(d.w, "# %s\n\nAgent: %s\nSession: %s\nRepo: %s\nBranch: %s\n\n", strings.ReplaceAll(title, "\n", " "), h.Session.Agent, h.Session.SessionID, value(h.Session.Repo), value(h.Session.Branch)); err != nil {
		return err
	}
	return printf(d.w, "Parent: %s\nCwd: %s\nRepo ID: %s\nAgent version: %s\nStarted: %s\nLast active: %s\n\n", value(h.Session.ParentID), value(h.Session.Cwd), value(h.Session.RepoID), value(h.Session.AgentVersion), instant(h.Session.StartedAt), instant(h.Session.LastActiveAt))
}
func (d *markdownDocument) turnsThrough(seq int) error {
	for d.nextTurn < len(d.h.Turns) && d.h.Turns[d.nextTurn].Seq <= seq {
		if err := writeTurn(d.w, d.h.Turns[d.nextTurn]); err != nil {
			return err
		}
		d.nextTurn++
	}
	return nil
}
func (d *markdownDocument) entry(e Entry) error {
	if err := d.turnsThrough(e.TurnSeq); err != nil {
		return err
	}
	if err := printf(d.w, "### %s (%d:%d)\n\nStored bytes: %d; at: %s\n\n", e.Kind, e.TurnSeq, e.Seq, e.Bytes, instant(e.At)); err != nil {
		return err
	}
	var err error
	if e.Text != nil {
		err = printf(d.w, "%s\n\n", *e.Text)
	} else {
		err = printf(d.w, "Stored bytes: %d; text: unknown\n\n", e.Bytes)
	}
	if err != nil {
		return err
	}
	if c := e.ToolCall; c != nil {
		return printf(d.w, "Tool: %s; status: %s; result item: %s\n\nNative ID: %s; arguments: %s; duration_ns: %s\n\n", c.Name, toolState(c.OK), number(c.ResultItemSeq), value(c.NativeID), value(c.ArgSummary), number(c.DurationNS))
	}
	return nil
}
func (d *markdownDocument) end() error {
	if err := d.turnsThrough(math.MaxInt); err != nil {
		return err
	}
	if err := printf(d.w, "## Usage\n\n"); err != nil {
		return err
	}
	for _, u := range d.h.Usage {
		if err := printf(d.w, "- Turn %d, response %s: input=%s output=%s cache_read=%s cache_write=%s cost_usd=%s\n", u.TurnSeq, u.Key, number(u.InputTokens), number(u.OutputTokens), number(u.CacheRead), number(u.CacheWrite), number(u.CostUSD)); err != nil {
			return err
		}
	}
	return nil
}
func writeTurn(w io.Writer, t Turn) error {
	return printf(w, "## Turn %d\n\nModel: %s; end: %s\n\nNative ID: %s; started: %s; ended: %s\n\n", t.Seq, value(t.Model), value(t.End), value(t.NativeID), instant(t.StartedAt), instant(t.EndedAt))
}
func instant(t *time.Time) string {
	if t == nil {
		return "unknown"
	}
	return t.UTC().Format(time.RFC3339Nano)
}
func value(s *string) string {
	if s == nil {
		return "unknown"
	}
	return *s
}
func number[T any](v *T) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprint(*v)
}
func toolState(ok *bool) string {
	if ok == nil {
		return "pending"
	}
	if *ok {
		return "OK"
	}
	return "failed"
}
