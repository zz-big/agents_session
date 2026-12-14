package claudecode

import (
	"time"

	"asx/internal/model"
	"asx/internal/provider/assemble"
)

func (c *checkpoint) consume(r record, offset int64) {
	if r.IsSidechain && c.Session.ParentID == nil {
		return
	}
	if seq := c.contextTurn(r); seq >= 0 {
		c.anchor(r, seq)
	}
	switch r.Type {
	case "user", "assistant", "system", "custom-title":
	case "attachment":
		if r.Attachment == nil {
			return
		}
		r = queuedInput(r)
	default:
		return
	}
	at := assemble.Time(r.Timestamp)
	c.metadata(r, at)
	if r.Type == "custom-title" {
		c.Title(r.CustomTitle)
		return
	}
	switch r.Type {
	case "user", "attachment":
		c.user(r, offset, at)
	case "assistant":
		c.assistant(r, offset, at)
	case "system":
		switch r.Subtype {
		case "compact_boundary":
			if c.Current >= 0 {
				c.Add(c.Current, model.ItemCompaction, "Context compacted", 0, at)
			}
		case "api_error":
		}
	}
}
func (c *checkpoint) metadata(r record, at *time.Time) {
	if r.Cwd != "" {
		c.SetCwd(r.Cwd)
		c.Settle()
	}
	c.SetBranch(r.GitBranch)
	c.SetVersion(r.Version)
	c.Seen(at)
}
func (c *checkpoint) newTurn(r record, at *time.Time, end model.TurnEnd) int {
	seq := c.Begin(at, r.PromptID)
	c.Finish(seq, end, nil)
	return seq
}

func (c *checkpoint) interruptTurn(seq int, at *time.Time) {
	if seq >= 0 {
		c.Finish(seq, model.TurnInterrupted, at)
	}
}

func (c *checkpoint) responseTurn(r record) int {
	if seq, ok := c.Responses.get(r.Message.ID); r.Message.ID != "" && ok {
		return seq
	}
	if seq, ok := c.AssistantRecords.get(r.UUID); r.UUID != "" && ok {
		return seq
	}
	return c.contextTurn(r)
}

func (c *checkpoint) contextTurn(r record) int {
	if seq, ok := c.Anchors.get(r.UUID); r.UUID != "" && ok {
		return seq
	}
	if seq, ok := c.Anchors.get(r.ParentUUID); r.ParentUUID != "" && ok {
		return seq
	}
	return c.Current
}
func (c *checkpoint) anchor(r record, seq int) {
	if r.UUID != "" {
		c.Anchors.set(r.UUID, seq)
	}
}
func (c *checkpoint) assistant(r record, offset int64, at *time.Time) {
	seq := c.responseTurn(r)
	if seq < 0 {
		seq = c.newTurn(record{}, nil, model.TurnUnknown)
	}
	if r.Message.ID != "" {
		c.Responses.set(r.Message.ID, seq)
	}
	if r.UUID != "" {
		c.AssistantRecords.set(r.UUID, seq)
	}
	contextSeq := c.contextTurn(r)
	if contextSeq < 0 {
		contextSeq = seq
	}
	c.anchor(r, contextSeq)
	c.SetModel(seq, r.Message.Model)
	for i, part := range contentBlocks(r.Message.Content) {
		c.assistantBlock(r, part, i, offset, seq, at)
	}
	if r.Message.ID != "" {
		u := r.Message.Usage
		c.Usage(seq, r.Message.ID, assemble.Tokens{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite})
	}
	if r.Message.StopReason == "end_turn" {
		c.Finish(seq, model.TurnCompleted, at)
	}
}
