package grokbuild

import (
	"errors"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type transcripts struct {
	p         *Provider
	parent    *string
	workspace string
}

func (t transcripts) source(ref model.SourceRef) (transcriptPath, bool) {
	source, ok := t.p.transcript(ref.Path)
	return source, ok && source.ref == ref
}

func (t transcripts) Start(ref model.SourceRef) (*checkpoint, error) {
	source, ok := t.source(ref)
	if !ok {
		return nil, fmt.Errorf("grokbuild: invalid source %s: %w", ref.Path, provider.ErrBroken)
	}
	c := &checkpoint{Recording: linefile.Recording{Recorder: assemble.NewRecorder(model.SessionKey{Agent: Agent, NativeID: source.id})}, Workspace: t.workspace}
	if t.parent != nil {
		c.SetParent(*t.parent)
		c.Settle()
	} else if t.workspace != "" {
		c.SetCwd(t.workspace)
		c.Settle()
	}
	return c, nil
}

func (t transcripts) Resume(c *checkpoint) bool { return c.Workspace == t.workspace }

var errRecord = errors.New("invalid Grok Build transcript record")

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
		return
	}
	text, at := in.text, in.at
	if at == nil {
		at = c.ContextAt
	}
	c.ContextAt = nil
	seq := c.Next(at, "")
	p.images(blocks, c.Attacher(seq, c.Add(seq, model.ItemUserMessage, text, 0, at)))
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
	case "":
		c.Unknown(linefile.MissingValue("turn_ended", "status"))
	}
	c.Finish(c.Current, end, nil)
}
