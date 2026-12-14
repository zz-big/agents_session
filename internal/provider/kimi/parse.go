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
	c := &checkpoint{Recording: linefile.Recording{Recorder: assemble.NewRecorder(model.SessionKey{Agent: Agent, NativeID: s.id})}}
	c.SetCwd(state.dir())
	return c, nil
}

func (transcripts) Resume(*checkpoint) bool { return true }

var errRecord = errors.New("invalid Kimi wire record")

func (transcripts) Decode(line []byte) (record, string, error) {
	r, kind, valid := decodeRecord(line)
	if !valid {
		return record{}, "", errRecord
	}
	return r, kind, nil
}

func (t transcripts) Translate(at linefile.Location, c *checkpoint, r record) error {
	c.consume(t.p, at, r, recordTime(r.Time))
	return nil
}

func (c *checkpoint) end(end model.TurnEnd, at *time.Time) {
	if c.Active() {
		c.Finish(c.Current, end, at)
	}
}

func (c *checkpoint) consume(p *Provider, loc linefile.Location, r record, at *time.Time) {
	switch r.Type {
	case "turn.prompt":
		c.prompt(p, r, at)
	case "turn.steer":
		seq := c.Open(at)
		text, tags := withoutAttachments(c.text(r.Input))
		p.promptAttachments(tags, c.Attacher(seq, c.Add(seq, model.ItemUserMessage, text, 0, at)))
	case "turn.cancel":
		c.end(model.TurnInterrupted, at)
	case "turn.ended":
		switch r.Reason {
		case "completed":
			c.end(model.TurnCompleted, at)
		default:
			c.Unknown("turn_ended/" + r.Reason)
			c.end(model.TurnUnknown, at)
		}
	case "llm.request":
		if r.Model != "" && c.Active() {
			c.SetModel(c.Current, r.Model)
		}
	case loopEvent:
		c.loop(p, loc, r.Event, at)
	}
}

func (c *checkpoint) prompt(p *Provider, r record, at *time.Time) {
	seq := c.Next(at, "")
	text, tags := withoutAttachments(withoutMeta(c.text(r.Input)))
	p.promptAttachments(tags, c.Attacher(seq, c.Add(seq, model.ItemUserMessage, text, 0, at)))
}

var injectedMeta = regexp.MustCompile(`\A<meta\s[^<>\n]*/>\n`)

func withoutMeta(text string) string {
	return injectedMeta.ReplaceAllString(text, "")
}

func (c *checkpoint) text(input []part) string {
	var parts []string
	for _, p := range input {
		if p.Type == "text" {
			parts = append(parts, p.Text)
			continue
		}
		c.Unknown("input/" + p.Type)
	}
	return strings.Join(parts, "\n\n")
}

func (c *checkpoint) loop(p *Provider, loc linefile.Location, e *event, at *time.Time) {
	switch e.Type {
	case "content.part":
		if e.Part == nil {
			return
		}
		seq := c.Open(at)
		c.NameTurn(seq, e.TurnID)
		switch e.Part.Type {
		case "text":
			c.Add(seq, model.ItemAssistantMessage, e.Part.Text, 0, at)
		case "think":
			c.Add(seq, model.ItemReasoning, e.Part.Think, 0, at)
		default:
			c.Unknown("part/" + e.Part.Type)
		}
	case "tool.call":
		seq := c.Open(at)
		c.NameTurn(seq, e.TurnID)
		c.ToolCall(seq, e.ToolCallID, e.Name, assemble.CompactJSON(e.Args), at)
	case "tool.result":
		if c.Current < 0 || e.Result == nil || !c.Awaits(c.Current, e.ToolCallID) {
			return
		}
		item := c.ToolResult(c.Current, e.ToolCallID, outputText(e.Result.Output), !e.Result.IsError, nil, at)
		p.resultImages(loc, e.Result.Output, c.Attacher(c.Current, item))
	case "step.end":
		seq := c.Open(at)
		c.NameTurn(seq, e.TurnID)
		if u := e.Usage; u != nil {
			key := e.MessageID
			if key == "" {
				key = e.UUID
			}
			c.Usage(seq, key, assemble.Tokens{Input: u.InputOther, Output: u.Output, CacheRead: u.InputCacheRead, CacheWrite: u.InputCacheCreation})
		}
		switch e.FinishReason {
		case "tool_use":
		case "end_turn":
			c.end(model.TurnCompleted, at)
		default:
			c.Unknown("finish/" + e.FinishReason)
		}
	}
}
