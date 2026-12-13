package claudecode

import (
	"strings"
	"time"

	"asx/internal/model"
)

type turnState struct {
	Turn     model.Turn
	NextItem int
	Pending  map[string]model.ToolCall
}

func (c *checkpoint) consume(r record, offset int64, b *model.Batch) {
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
	at := recordTime(r.Timestamp)
	c.metadata(r, at)
	b.Sessions = []model.Session{c.Session}
	if r.Type == "custom-title" {
		b.Titles = append(b.Titles, model.SessionTitle{Session: c.Session.Key, Title: r.CustomTitle, UpdatedAt: at})
		return
	}
	switch r.Type {
	case "user", "attachment":
		c.user(r, offset, at, b)
	case "assistant":
		c.assistant(r, offset, at, b)
	case "system":
		switch r.Subtype {
		case "compact_boundary":
			if c.Current >= 0 {
				c.Turns[c.Current].add(model.ItemCompaction, "Context compacted", at, b)
			}
		case "api_error":
		}
	}
}
func (c *checkpoint) metadata(r record, at *time.Time) {
	if r.Cwd != "" && c.Session.Cwd == nil {
		c.Session.Cwd = pointer(r.Cwd)
	}
	if r.GitBranch != "" {
		c.Session.Branch = pointer(r.GitBranch)
	}
	if r.Version != "" {
		c.Session.AgentVersion = pointer(r.Version)
	}
	if at != nil {
		if c.Session.StartedAt == nil || at.Before(*c.Session.StartedAt) {
			c.Session.StartedAt = at
		}
		if c.Session.LastActiveAt == nil || at.After(*c.Session.LastActiveAt) {
			c.Session.LastActiveAt = at
		}
	}
}
func (c *checkpoint) newTurn(r record, at *time.Time, end model.TurnEnd) int {
	seq := len(c.Turns)
	turn := model.Turn{Session: c.Session.Key, Seq: seq, StartedAt: at, End: end}
	if r.PromptID != "" {
		turn.NativeID = pointer(r.PromptID)
	}
	c.Turns = append(c.Turns, turnState{Turn: turn, Pending: map[string]model.ToolCall{}})
	c.Current = seq
	return seq
}

func (c *checkpoint) interruptTurn(seq int, at *time.Time, b *model.Batch) {
	if seq < 0 {
		return
	}
	turn := &c.Turns[seq].Turn
	switch turn.End {
	case model.TurnOpen, model.TurnUnknown:
		turn.End = model.TurnInterrupted
		turn.EndedAt = at
		b.Turns = append(b.Turns, *turn)
	}
}

func (c *checkpoint) responseTurn(r record) int {
	if seq, ok := c.Responses[r.Message.ID]; r.Message.ID != "" && ok {
		return seq
	}
	if seq, ok := c.AssistantRecords[r.UUID]; r.UUID != "" && ok {
		return seq
	}
	return c.contextTurn(r)
}

func (c *checkpoint) contextTurn(r record) int {
	if seq, ok := c.Anchors[r.UUID]; r.UUID != "" && ok {
		return seq
	}
	if seq, ok := c.Anchors[r.ParentUUID]; r.ParentUUID != "" && ok {
		return seq
	}
	return c.Current
}
func (c *checkpoint) anchor(r record, seq int) {
	if r.UUID != "" {
		c.Anchors[r.UUID] = seq
	}
}
func (c *checkpoint) assistant(r record, offset int64, at *time.Time, b *model.Batch) {
	seq := c.responseTurn(r)
	if seq < 0 {
		seq = c.newTurn(record{}, nil, model.TurnUnknown)
	}
	if r.Message.ID != "" {
		c.Responses[r.Message.ID] = seq
	}
	if r.UUID != "" {
		c.AssistantRecords[r.UUID] = seq
	}
	contextSeq := c.contextTurn(r)
	if contextSeq < 0 {
		contextSeq = seq
	}
	c.anchor(r, contextSeq)
	t := &c.Turns[seq]
	if r.Message.Model != "" {
		t.Turn.Model = pointer(r.Message.Model)
	}
	for i, part := range contentBlocks(r.Message.Content) {
		c.assistantBlock(r, part, i, offset, seq, at, b)
	}
	if r.Message.ID != "" {
		u := r.Message.Usage
		b.Usage = append(b.Usage, model.Usage{Session: c.Session.Key, TurnSeq: seq, Key: r.Message.ID, InputTokens: u.Input, OutputTokens: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite})
	}
	if r.Message.StopReason == "end_turn" {
		t.Turn.End = model.TurnCompleted
		t.Turn.EndedAt = at
	}
	b.Turns = append(b.Turns, t.Turn)
}
func (t *turnState) add(kind model.ItemKind, value string, at *time.Time, b *model.Batch) int {
	seq := t.NextItem
	t.NextItem++
	b.Items = append(b.Items, makeItem(t.Turn, seq, kind, value, at))
	return seq
}
func makeItem(turn model.Turn, seq int, kind model.ItemKind, value string, at *time.Time) model.Item {
	item := model.Item{Session: turn.Session, TurnSeq: turn.Seq, Seq: seq, Kind: kind, Bytes: int64(len(value)), At: at}
	if kind == model.ItemToolCall || kind == model.ItemToolResult {
		value = boundedText(value, 64<<10)
	}
	if value != "" || kind == model.ItemUserMessage {
		item.Text = pointer(value)
	}
	return item
}
func boundedText(value string, limit int) string {
	if len(value) > limit {
		return strings.ToValidUTF8(value[:limit], "")
	}
	return value
}
