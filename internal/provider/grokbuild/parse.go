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
		Timeline: assemble.NewTimeline(model.Session{Key: model.SessionKey{Agent: Agent, NativeID: source.id}, ParentID: source.parent}),
		Identity: source.id,
		Project:  source.project,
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
		c.ended(r.Status, b)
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
	c.Close(model.TurnUnknown, b)
	text, at := in.text, in.at
	if at == nil {
		at = c.Pending
	}
	c.Pending = nil
	t := c.Begin(at, b)
	t.Add(model.ItemUserMessage, text, 0, at, b)
	c.unknownBlocks(blocks, b, "text")
	b.Turns = append(b.Turns, t.Turn)
}

func (c *checkpoint) assistant(blocks []block, b *model.Batch) {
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
	c.locate(blocks, b)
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
		linefile.ReportUnknown(b, "turn_ended/"+status)
		c.End(model.TurnUnknown, nil, b)
	}
}

func (c *checkpoint) unknownBlocks(blocks []block, b *model.Batch, known ...string) {
	for _, blk := range blocks {
		if !slices.Contains(known, blk.Type) {
			linefile.ReportUnknown(b, "content/"+blk.Type)
		}
	}
}
