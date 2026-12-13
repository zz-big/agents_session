package grokbuild

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

func (p *Provider) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	if id, ok := p.metaRef(ref); ok {
		return p.parseMeta(ctx, ref, id)
	}
	if err := ctx.Err(); err != nil {
		return provider.ParseResult{}, err
	}
	return linefile.Parse(ctx, ref, cur, lim, nil, transcripts{p})
}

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
	return &checkpoint{
		Identity: source.id,
		Project:  source.project,
		Session:  model.Session{Key: model.SessionKey{Agent: Agent, NativeID: source.id}, ParentID: source.parent},
	}, nil
}

func (t transcripts) Resume(ref model.SourceRef, c *checkpoint) bool {
	source, ok := t.source(ref)
	return ok && c.resumes(source)
}

var errRecord = errors.New("invalid Grok Build transcript record")

func (transcripts) Line(_ model.SourceRef, c *checkpoint, _ int64, line []byte, b *model.Batch) error {
	r, kind, valid := decodeRecord(line)
	if !valid {
		return errRecord
	}
	Catalog.Report(kind, b)
	c.consume(r, b)
	return nil
}

func (c *checkpoint) consume(r record, b *model.Batch) {
	switch {
	case r.Type == "turn_ended":
		c.end(r.Status, b)
	case r.Type != "":
	case r.Role == "user":
		c.user(r.Message.Content, b)
	case r.Role == "assistant":
		c.assistant(r.Message.Content, b)
	}
}

func (c *checkpoint) user(blocks []block, b *model.Batch) {
	in := userInput(blocks)
	if in.context {
		if in.at != nil {
			c.Pending = in.at
		}
		c.unknownBlocks(blocks, b, "text")
		return
	}
	c.close(model.TurnUnknown, b)
	text, at := in.text, in.at
	if at == nil {
		at = c.Pending
	}
	c.Pending = nil
	t := assemble.NewTurn(model.Turn{Session: c.Session.Key, Seq: c.Turns, StartedAt: at, End: model.TurnOpen})
	c.Current, c.Ended = &t, false
	c.Turns++
	if at != nil {
		if c.Session.StartedAt == nil || at.Before(*c.Session.StartedAt) {
			c.Session.StartedAt = at
		}
		if c.Session.LastActiveAt == nil || at.After(*c.Session.LastActiveAt) {
			c.Session.LastActiveAt = at
		}
	}
	b.Sessions = []model.Session{c.Session}
	c.Current.Add(model.ItemUserMessage, text, 0, at, b)
	c.unknownBlocks(blocks, b, "text")
	b.Turns = append(b.Turns, c.Current.Turn)
}

func (c *checkpoint) assistant(blocks []block, b *model.Batch) {
	if c.Current == nil || c.Ended {
		c.close(model.TurnUnknown, b)
		t := assemble.NewTurn(model.Turn{Session: c.Session.Key, Seq: c.Turns, End: model.TurnOpen})
		c.Current, c.Ended = &t, false
		c.Turns++
		b.Sessions = []model.Session{c.Session}
		b.Turns = append(b.Turns, c.Current.Turn)
	}
	t := c.Current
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
	c.locate(blocks, b)
}

func (c *checkpoint) end(status string, b *model.Batch) {
	if c.Current == nil || c.Ended {
		return
	}
	switch status {
	case "success":
		c.Current.Turn.End = model.TurnCompleted
	case "aborted":
		c.Current.Turn.End = model.TurnInterrupted
	case "error":
		c.Current.Turn.End = model.TurnError
	default:
		c.Current.Turn.End = model.TurnUnknown
		report(b, "turn_ended/"+status)
	}
	c.Ended = true
	b.Turns = append(b.Turns, c.Current.Turn)
}

func (c *checkpoint) close(end model.TurnEnd, b *model.Batch) {
	if c.Current != nil && !c.Ended {
		c.Current.Turn.End = end
		c.Ended = true
		b.Turns = append(b.Turns, c.Current.Turn)
	}
}

func (c *checkpoint) unknownBlocks(blocks []block, b *model.Batch, known ...string) {
	for _, blk := range blocks {
		if !slices.Contains(known, blk.Type) {
			report(b, "content/"+blk.Type)
		}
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
