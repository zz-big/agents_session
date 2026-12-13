package kimi

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

func (p *Provider) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	s, ok := p.source(ref)
	if !ok {
		return provider.ParseResult{}, fmt.Errorf("kimi: invalid source %s: %w", ref.Path, provider.ErrBroken)
	}
	switch s.kind {
	case stateSource:
		return p.parseState(ctx, ref, s)
	case titleSource:
		return p.parseTitle(ctx, ref, s)
	}
	if err := ctx.Err(); err != nil {
		return provider.ParseResult{}, err
	}
	return linefile.Parse(ctx, ref, cur, lim, nil, transcripts{p})
}

type transcripts struct{ p *Provider }

func (t transcripts) Start(ref model.SourceRef) (*checkpoint, error) {
	s, ok := t.p.source(ref)
	if !ok || s.kind != wireSource {
		return nil, fmt.Errorf("kimi: invalid source %s: %w", ref.Path, provider.ErrBroken)
	}
	state, _, err := readState(s.dir)
	if err != nil {
		return nil, fmt.Errorf("kimi: session state of %s: %w", s.id, err)
	}
	session := model.Session{Key: model.SessionKey{Agent: Agent, NativeID: s.id}}
	if dir := state.dir(); dir != "" {
		session.Cwd = &dir
	}
	return &checkpoint{Identity: s.id, Session: session}, nil
}

func (t transcripts) Resume(ref model.SourceRef, c *checkpoint) bool {
	s, ok := t.p.source(ref)
	return ok && s.kind == wireSource && c.resumes(s)
}

func (transcripts) Identity(c *checkpoint) (model.Session, bool) { return c.Session, false }

var errRecord = errors.New("invalid Kimi wire record")

func (transcripts) Line(_ model.SourceRef, c *checkpoint, _ int64, line []byte, b *model.Batch) error {
	r, kind, valid := decodeRecord(line)
	if !valid {
		return errRecord
	}
	Catalog.Report(kind, b)
	c.consume(r, recordTime(r.Time), b)
	return nil
}

func (c *checkpoint) consume(r record, at *time.Time, b *model.Batch) {
	switch r.Type {
	case "turn.prompt":
		c.prompt(r, at, b)
	case "turn.steer":
		c.open(at, b).Add(model.ItemUserMessage, c.text(r.Input, b), 0, at, b)
	case "turn.cancel":
		c.end(model.TurnInterrupted, at, b)
	case "turn.ended":
		switch r.Reason {
		case "completed":
			c.end(model.TurnCompleted, at, b)
		default:
			report(b, "turn_ended/"+r.Reason)
			c.end(model.TurnUnknown, at, b)
		}
	case "llm.request":
		if r.Model != "" && c.Current != nil && !c.Ended {
			c.Current.Turn.Model = new(r.Model)
			b.Turns = append(b.Turns, c.Current.Turn)
		}
	case loopEvent:
		c.loop(r.Event, at, b)
	}
}

func (c *checkpoint) prompt(r record, at *time.Time, b *model.Batch) {
	c.close(model.TurnUnknown, b)
	t := c.begin(at, b)
	t.Add(model.ItemUserMessage, withoutMeta(c.text(r.Input, b)), 0, at, b)
	b.Turns = append(b.Turns, t.Turn)
}

var injectedMeta = regexp.MustCompile(`\A<meta\s[^<>\n]*/>\n`)

func withoutMeta(text string) string {
	return injectedMeta.ReplaceAllString(text, "")
}

func (c *checkpoint) text(input []part, b *model.Batch) string {
	var parts []string
	for _, p := range input {
		if p.Type == "text" {
			parts = append(parts, p.Text)
			continue
		}
		report(b, "input/"+p.Type)
	}
	return strings.Join(parts, "\n\n")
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

func (c *checkpoint) loop(e *event, at *time.Time, b *model.Batch) {
	switch e.Type {
	case "content.part":
		if e.Part == nil {
			return
		}
		t := c.open(at, b)
		c.adopt(e.TurnID, b)
		switch e.Part.Type {
		case "text":
			t.Add(model.ItemAssistantMessage, e.Part.Text, 0, at, b)
		case "think":
			t.Add(model.ItemReasoning, e.Part.Think, 0, at, b)
		default:
			report(b, "part/"+e.Part.Type)
		}
	case "tool.call":
		t := c.open(at, b)
		c.adopt(e.TurnID, b)
		args := ""
		if len(e.Args) > 0 {
			args = assemble.CompactJSON(e.Args)
		}
		seq := t.Add(model.ItemToolCall, assemble.CallText(e.Name, args), 0, at, b)
		t.Call(e.ToolCallID, e.Name, args, seq, b)
	case "tool.result":
		if c.Current == nil || e.Result == nil || !c.Current.Awaits(e.ToolCallID) {
			return
		}
		c.touch(at, b)
		seq := c.Current.Add(model.ItemToolResult, outputText(e.Result.Output), 0, at, b)
		c.Current.Result(e.ToolCallID, seq, !e.Result.IsError, nil, b)
	case "step.end":
		t := c.open(at, b)
		c.adopt(e.TurnID, b)
		if u := e.Usage; u != nil {
			key := e.MessageID
			if key == "" {
				key = e.UUID
			}
			b.Usage = append(b.Usage, model.Usage{Session: c.Session.Key, TurnSeq: t.Turn.Seq, Key: key, InputTokens: u.InputOther, OutputTokens: u.Output, CacheRead: u.InputCacheRead, CacheWrite: u.InputCacheCreation})
		}
		switch e.FinishReason {
		case "tool_use":
		case "end_turn":
			c.end(model.TurnCompleted, at, b)
		default:
			report(b, "finish/"+e.FinishReason)
		}
	}
}

func (c *checkpoint) adopt(turnID string, b *model.Batch) {
	if turnID == "" || c.Current.Turn.NativeID != nil {
		return
	}
	c.Current.Turn.NativeID = new(turnID)
	b.Turns = append(b.Turns, c.Current.Turn)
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
