package kimi

import (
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

type transcripts struct{ p *Provider }

func (t transcripts) Start(ref model.SourceRef) (*checkpoint, error) {
	s, ok := t.p.source(ref)
	if !ok {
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
	return &checkpoint{Timeline: assemble.NewTimeline(session)}, nil
}

func (transcripts) Resume(_ model.SourceRef, c *checkpoint) bool { return c.Timeline.Consistent() }

func (transcripts) Identity(c *checkpoint) (model.Session, bool) { return c.Session, false }

var errRecord = errors.New("invalid Kimi wire record")

func (t transcripts) Line(at linefile.Location, c *checkpoint, line []byte, b *model.Batch) error {
	r, kind, valid := decodeRecord(line)
	if !valid {
		return errRecord
	}
	Catalog.Check(kind, b)
	c.consume(t.p, at, r, recordTime(r.Time), b)
	return nil
}

func (c *checkpoint) consume(p *Provider, loc linefile.Location, r record, at *time.Time, b *model.Batch) {
	switch r.Type {
	case "turn.prompt":
		c.prompt(p, r, at, b)
	case "turn.steer":
		t := c.Open(at, b)
		text, tags := withoutAttachments(c.text(r.Input, b))
		c.promptAttachments(p, tags, t.Turn.Seq, t.Add(model.ItemUserMessage, text, 0, at, b), b)
	case "turn.cancel":
		c.End(model.TurnInterrupted, at, b)
	case "turn.ended":
		switch r.Reason {
		case "completed":
			c.End(model.TurnCompleted, at, b)
		default:
			linefile.Unknown(b, "turn_ended/"+r.Reason)
			c.End(model.TurnUnknown, at, b)
		}
	case "llm.request":
		if r.Model != "" && c.Current != nil && !c.Ended {
			c.Current.Turn.Model = new(r.Model)
			b.Turns = append(b.Turns, c.Current.Turn)
		}
	case loopEvent:
		c.loop(p, loc, r.Event, at, b)
	}
}

func (c *checkpoint) prompt(p *Provider, r record, at *time.Time, b *model.Batch) {
	c.Close(model.TurnUnknown, b)
	t := c.Begin(at, b)
	text, tags := withoutAttachments(withoutMeta(c.text(r.Input, b)))
	c.promptAttachments(p, tags, t.Turn.Seq, t.Add(model.ItemUserMessage, text, 0, at, b), b)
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
		linefile.Unknown(b, "input/"+p.Type)
	}
	return strings.Join(parts, "\n\n")
}

func (c *checkpoint) loop(p *Provider, loc linefile.Location, e *event, at *time.Time, b *model.Batch) {
	switch e.Type {
	case "content.part":
		if e.Part == nil {
			return
		}
		t := c.Open(at, b)
		c.adopt(e.TurnID, b)
		switch e.Part.Type {
		case "text":
			t.Add(model.ItemAssistantMessage, e.Part.Text, 0, at, b)
		case "think":
			t.Add(model.ItemReasoning, e.Part.Think, 0, at, b)
		default:
			linefile.Unknown(b, "part/"+e.Part.Type)
		}
	case "tool.call":
		t := c.Open(at, b)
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
		c.Touch(at, b)
		seq := c.Current.Add(model.ItemToolResult, outputText(e.Result.Output), 0, at, b)
		c.Current.Result(e.ToolCallID, seq, !e.Result.IsError, nil, b)
		c.resultImages(p, loc, e.Result.Output, c.Current.Turn.Seq, seq, b)
	case "step.end":
		t := c.Open(at, b)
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
			c.End(model.TurnCompleted, at, b)
		default:
			linefile.Unknown(b, "finish/"+e.FinishReason)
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
