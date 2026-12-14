package grokbuild

import (
	"errors"
	"fmt"
	"slices"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type transcripts struct{ p *Provider }

func (t transcripts) source(ref model.SourceRef) (transcriptPath, bool) {
	source, ok := t.p.transcript(ref.Path)
	return source, ok && source.ref == ref
}

func (t transcripts) Start(ref model.SourceRef) (*checkpoint, error) {
	source, ok := t.source(ref)
	if !ok {
		return nil, fmt.Errorf("grokbuild: invalid source %s: %w", ref.Path, provider.ErrBroken)
	}
	return &checkpoint{Timeline: assemble.NewTimeline(model.Session{Key: model.SessionKey{Agent: Agent, NativeID: source.id}, ParentID: source.parent})}, nil
}

func (transcripts) Resume(_ model.SourceRef, c *checkpoint) bool { return c.Timeline.Consistent() }

var errRecord = errors.New("invalid Grok Build transcript record")

func (t transcripts) Line(at linefile.Location, c *checkpoint, line []byte, b *model.Batch) error {
	r, kind, valid := decodeRecord(line)
	if !valid {
		return errRecord
	}
	Catalog.Check(kind, b)
	source, _ := t.source(at.Ref)
	c.consume(t.p, source.project, r, b)
	return nil
}

func (c *checkpoint) consume(p *Provider, project string, r record, b *model.Batch) {
	switch {
	case r.Type == "turn_ended":
		c.ended(r.Status, b)
	case r.Type != "":
	case r.Role == "user":
		c.user(p, r.Message.Content, b)
	case r.Role == "assistant":
		c.assistant(project, r.Message.Content, b)
	}
}

func (c *checkpoint) user(p *Provider, blocks []block, b *model.Batch) {
	in := userInput(blocks)
	if in.context {
		if in.at != nil {
			c.ContextAt = in.at
		}
		c.unknownBlocks(blocks, b, "text")
		return
	}
	c.Close(model.TurnUnknown, b)
	text, at := in.text, in.at
	if at == nil {
		at = c.ContextAt
	}
	c.ContextAt = nil
	t := c.Begin(at, b)
	c.images(p, blocks, t.Turn.Seq, t.Add(model.ItemUserMessage, text, 0, at, b), b)
	c.unknownBlocks(blocks, b, "text")
	b.Turns = append(b.Turns, t.Turn)
}

func (c *checkpoint) assistant(project string, blocks []block, b *model.Batch) {
	t := c.Open(nil, b)
	for _, blk := range blocks {
		switch blk.Type {
		case "text":
			t.Add(model.ItemAssistantMessage, blk.Text, 0, nil, b)
		case "tool_use":
			args := ""
			if len(blk.Input) > 0 {
				args = assemble.CompactJSON(blk.Input)
			}
			seq := t.Add(model.ItemToolCall, assemble.CallText(blk.Name, args), 0, nil, b)
			t.Call("", blk.Name, args, seq, b)
		}
	}
	c.unknownBlocks(blocks, b, "text", "tool_use")
	c.locate(project, blocks, b)
}

func (c *checkpoint) ended(status string, b *model.Batch) {
	if !c.Active() {
		return
	}
	switch status {
	case "success":
		c.End(model.TurnCompleted, nil, b)
	case "aborted":
		c.End(model.TurnInterrupted, nil, b)
	case "error":
		c.End(model.TurnError, nil, b)
	default:
		linefile.Unknown(b, "turn_ended/"+status)
		c.End(model.TurnUnknown, nil, b)
	}
}

func (c *checkpoint) unknownBlocks(blocks []block, b *model.Batch, known ...string) {
	for _, blk := range blocks {
		if !slices.Contains(known, blk.Type) {
			linefile.Unknown(b, "content/"+blk.Type)
		}
	}
}

func (transcripts) Identity(c *checkpoint) (model.Session, bool) {
	return c.Session, c.Session.Cwd != nil || c.Session.ParentID != nil
}
