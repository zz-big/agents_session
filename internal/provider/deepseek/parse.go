package deepseek

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

func (p *Provider) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	if _, ok := p.sessionID(ref); !ok {
		return provider.ParseResult{}, fmt.Errorf("deepseek: invalid source %s: %w", ref.Path, provider.ErrBroken)
	}
	if err := ctx.Err(); err != nil {
		return provider.ParseResult{}, err
	}
	return linefile.Parse(ctx, ref, cur, lim, appendedZstd, transcripts{p})
}

type transcripts struct{ p *Provider }

func (t transcripts) Start(ref model.SourceRef) (*checkpoint, error) {
	id, ok := t.p.sessionID(ref)
	if !ok {
		return nil, fmt.Errorf("deepseek: invalid source %s: %w", ref.Path, provider.ErrBroken)
	}
	return &checkpoint{Identity: id, Session: model.Session{Key: model.SessionKey{Agent: Agent, NativeID: id}}, Durations: map[string]int64{}}, nil
}

func (t transcripts) Resume(ref model.SourceRef, c *checkpoint) bool {
	id, ok := t.p.sessionID(ref)
	return ok && c.resumes(id)
}

func (transcripts) Identity(c *checkpoint) (model.Session, bool) { return c.Session, c.Header }

var errRecord = errors.New("invalid DeepSeek Harness session record")

func (transcripts) Line(ref model.SourceRef, c *checkpoint, _ int64, line []byte, b *model.Batch) error {
	r, ok := decodeRecord(line)
	if !ok {
		return errRecord
	}
	Catalog.Report(r.Type, b)
	return c.consume(ref, r, millis(r.Time), b)
}

func data[T any](r record) (T, error) {
	var v T
	if err := json.Unmarshal(r.Data, &v); err != nil {
		return v, fmt.Errorf("%w: %s data: %v", errRecord, r.Type, err)
	}
	return v, nil
}

func (c *checkpoint) consume(ref model.SourceRef, r record, at *time.Time, b *model.Batch) error {
	switch r.Type {
	case "session":
		c.header(ref, r, b)
	case "turn/start":
		d, err := data[turnData](r)
		if err != nil {
			return err
		}
		c.close(model.TurnUnknown, b)
		t := c.begin(at, b)
		t.Turn.NativeID = new(strconv.Itoa(d.Turn))
		b.Turns = append(b.Turns, t.Turn)
	case "turn/end":
		d, err := data[turnData](r)
		if err != nil {
			return err
		}
		kind := ""
		if d.Reason != nil {
			kind = d.Reason.Kind
		}
		switch kind {
		case "completed":
			c.end(model.TurnCompleted, at, b)
		case "error":
			c.end(model.TurnError, at, b)
		default:
			report(b, "turn_end/"+kind)
			c.end(model.TurnUnknown, at, b)
		}
	case "user/message":
		m, err := data[message](r)
		if err != nil {
			return err
		}
		c.user(m, at, b)
	case "assistant/message":
		d, err := data[assistantData](r)
		if err != nil {
			return err
		}
		c.assistant(d, at, b)
	case "tool/call":
		d, err := data[toolCallData](r)
		if err != nil {
			return err
		}
		t := c.open(at, b)
		seq := t.Add(model.ItemToolCall, assemble.CallText(d.Name, d.Arguments), 0, at, b)
		t.Call(d.CallID, d.Name, d.Arguments, seq, b)
	case "job/settled":
		d, err := data[jobData](r)
		if err != nil {
			return err
		}
		if d.ToolCall.CallID != "" && d.StartedAt > 0 && d.FinishedAt >= d.StartedAt {
			c.Durations[d.ToolCall.CallID] = d.FinishedAt - d.StartedAt
		}
	case "tool/result":
		d, err := data[toolResultData](r)
		if err != nil {
			return err
		}
		c.result(d.Message, at, b)
	case "session/title":
		d, err := data[titleData](r)
		if err != nil {
			return err
		}
		if title := strings.TrimSpace(d.Title); title != "" {
			b.Titles = append(b.Titles, model.SessionTitle{Session: c.Session.Key, Title: title, UpdatedAt: at})
		}
	case "request/header":
		d, err := data[headerData](r)
		if err != nil {
			return err
		}
		c.model(d.Header.Config.Model, b)
	}
	return nil
}

func (c *checkpoint) header(ref model.SourceRef, r record, b *model.Batch) {
	if c.Header {
		return
	}
	c.Header = true
	if r.ID != c.Identity {
		b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: "session_id", Code: model.DiagnosticIdentityConflict, Message: fmt.Sprintf("session header names %q, directory names %q", r.ID, c.Identity)})
	}
	if r.Cwd != "" {
		c.Session.Cwd = new(r.Cwd)
	}
	if at := millis(r.CreatedAt); at != nil {
		c.Session.StartedAt = at
	}
	c.touch(millis(r.CreatedAt), b)
}

func (c *checkpoint) user(m message, at *time.Time, b *model.Batch) {
	if contextSources[m.Source.Kind] {
		return
	}
	if m.Source.Kind != "user" {
		report(b, "user_source/"+m.Source.Kind)
		return
	}
	for _, p := range m.Content {
		if p.Type != "text" {
			report(b, "input/"+p.Type)
		}
	}
	c.open(at, b).Add(model.ItemUserMessage, texts(m.Content), 0, at, b)
}

func (c *checkpoint) assistant(d assistantData, at *time.Time, b *model.Batch) {
	t := c.open(at, b)
	c.model(d.Message.Source.Model, b)
	for _, p := range d.Message.Content {
		switch p.Type {
		case "text":
			t.Add(model.ItemAssistantMessage, p.Text, 0, at, b)
		case "reasoning":
			t.Add(model.ItemReasoning, p.Text, 0, at, b)
		case "tool-call":
		default:
			report(b, "part/"+p.Type)
		}
	}
	if u := d.Usage; u != nil {
		b.Usage = append(b.Usage, model.Usage{Session: c.Session.Key, TurnSeq: t.Turn.Seq, Key: d.Message.ID, InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, CacheRead: u.CacheReadTokens, CacheWrite: u.CacheWriteTokens})
	}
}

func (c *checkpoint) result(m message, at *time.Time, b *model.Batch) {
	if c.Current == nil || !c.Current.Awaits(m.ToolCallID) {
		return
	}
	c.touch(at, b)
	var dur *time.Duration
	if ms, ok := c.Durations[m.ToolCallID]; ok {
		dur = new(time.Duration(ms) * time.Millisecond)
		delete(c.Durations, m.ToolCallID)
	}
	seq := c.Current.Add(model.ItemToolResult, texts(m.Content), 0, at, b)
	c.Current.Result(m.ToolCallID, seq, !m.IsError, dur, b)
}

func (c *checkpoint) model(name string, b *model.Batch) {
	if name == "" || c.Current == nil || c.Ended || (c.Current.Turn.Model != nil && *c.Current.Turn.Model == name) {
		return
	}
	c.Current.Turn.Model = new(name)
	b.Turns = append(b.Turns, c.Current.Turn)
}

func (c *checkpoint) begin(at *time.Time, b *model.Batch) *assemble.Turn {
	t := assemble.NewTurn(model.Turn{Session: c.Session.Key, Seq: c.Turns, StartedAt: at, End: model.TurnOpen})
	c.Current, c.Ended = &t, false
	c.Turns++
	if at != nil && (c.Session.StartedAt == nil || at.Before(*c.Session.StartedAt)) {
		c.Session.StartedAt = at
	}
	c.touch(at, b)
	return c.Current
}

func (c *checkpoint) open(at *time.Time, b *model.Batch) *assemble.Turn {
	if c.Current == nil || c.Ended {
		c.begin(nil, b)
		b.Turns = append(b.Turns, c.Current.Turn)
	}
	c.touch(at, b)
	return c.Current
}

func (c *checkpoint) touch(at *time.Time, b *model.Batch) {
	if at != nil && (c.Session.LastActiveAt == nil || at.After(*c.Session.LastActiveAt)) {
		c.Session.LastActiveAt = at
	}
	b.Sessions = []model.Session{c.Session}
}

func (c *checkpoint) end(end model.TurnEnd, at *time.Time, b *model.Batch) {
	if c.Current == nil || c.Ended {
		return
	}
	c.Current.Turn.End = end
	c.Current.Turn.EndedAt = at
	c.Ended = true
	c.touch(at, b)
	b.Turns = append(b.Turns, c.Current.Turn)
}

func (c *checkpoint) close(end model.TurnEnd, b *model.Batch) {
	if c.Current != nil && !c.Ended {
		c.Current.Turn.End = end
		c.Ended = true
		b.Turns = append(b.Turns, c.Current.Turn)
	}
}

func report(b *model.Batch, kind string) {
	key := linefile.UnknownKey(kind)
	for _, d := range b.Diagnostics {
		if d.Key == key {
			return
		}
	}
	b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: key, Code: model.DiagnosticUnknownRecord, Message: fmt.Sprintf("record kind %q is not handled", kind)})
}
