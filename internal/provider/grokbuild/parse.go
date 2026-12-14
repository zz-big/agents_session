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
	c := &checkpoint{Recording: linefile.Recording{Recorder: assemble.NewRecorder(model.SessionKey{Agent: Agent, NativeID: source.id})}}
	if source.parent != nil {
		c.SetParent(*source.parent)
		c.Settle()
	}
	return c, nil
}

func (transcripts) Resume(*checkpoint) bool { return true }

var errRecord = errors.New("invalid Grok Build transcript record")

func (transcripts) Decode(line []byte) (record, string, error) {
	r, kind, valid := decodeRecord(line)
	if !valid {
		return record{}, "", errRecord
	}
	return r, kind, nil
}

func (t transcripts) Translate(at linefile.Location, c *checkpoint, r record) error {
	source, _ := t.source(at.Ref)
	switch {
	case r.Type == "turn_ended":
		c.ended(r.Status)
	case r.Type != "":
	case r.Role == "user":
		c.user(t.p, r.Message.Content)
	case r.Role == "assistant":
		c.assistant(source.project, r.Message.Content)
	}
	return nil
}

func (c *checkpoint) user(p *Provider, blocks []block) {
	in := userInput(blocks)
	if in.context {
		if in.at != nil {
			c.ContextAt = in.at
		}
		c.unknownBlocks(blocks, "text")
		return
	}
	text, at := in.text, in.at
	if at == nil {
		at = c.ContextAt
	}
	c.ContextAt = nil
	seq := c.Next(at, "")
	p.images(blocks, c.Attacher(seq, c.Add(seq, model.ItemUserMessage, text, 0, at)))
	c.unknownBlocks(blocks, "text")
}

func (c *checkpoint) assistant(project string, blocks []block) {
	seq := c.Open(nil)
	for _, blk := range blocks {
		switch blk.Type {
		case "text":
			c.Add(seq, model.ItemAssistantMessage, blk.Text, 0, nil)
		case "tool_use":
			c.ToolCall(seq, "", blk.Name, assemble.CompactJSON(blk.Input), nil)
		}
	}
	c.unknownBlocks(blocks, "text", "tool_use")
	c.locate(project, blocks)
}

func (c *checkpoint) ended(status string) {
	if !c.Active() {
		return
	}
	end := model.TurnUnknown
	switch status {
	case "success":
		end = model.TurnCompleted
	case "aborted":
		end = model.TurnInterrupted
	case "error":
		end = model.TurnError
	default:
		c.Unknown("turn_ended/" + status)
	}
	c.Finish(c.Current, end, nil)
}

func (c *checkpoint) unknownBlocks(blocks []block, known ...string) {
	for _, blk := range blocks {
		if !slices.Contains(known, blk.Type) {
			c.Unknown("content/" + blk.Type)
		}
	}
}
