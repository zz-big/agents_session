package codex

import (
	"time"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

func (c *checkpoint) ensureTurn(id string, t *time.Time, b *model.Batch) *assemble.Turn {
	seq, created := c.Turns.Ensure(id, model.Turn{Session: c.Session.Key, StartedAt: t, End: model.TurnOpen})
	if created {
		b.Turns = append(b.Turns, c.Turns.List[seq].Turn)
	}
	c.Turns.Current = seq
	return &c.Turns.List[seq]
}

func (c *checkpoint) resolveTurn(id string) *assemble.Turn {
	if id == "" {
		return c.Turns.Active()
	}
	turn, _ := c.Turns.Find(id)
	return turn
}

func (c *checkpoint) consume(at linefile.Location, r record, o object, b *model.Batch) {
	t := assemble.Time(r.Timestamp)
	if r.Type == "session_meta" {
		c.metadata(rolloutID(at.Ref.Path), o, t)
		return
	}
	if c.Session.Key.NativeID == "" {
		return
	}
	if t != nil && (c.Session.LastActiveAt == nil || t.After(*c.Session.LastActiveAt)) {
		c.Session.LastActiveAt = t
	}
	turnID := str(o["turn_id"])
	if c.PendingImagesAt != nil && !awaitsUserMessage(r.Type, o) {
		c.PendingImagesAt, c.pendingImages = nil, nil
	}
	switch r.Type {
	case "event_msg":
		c.event(at, r, o, t, b)
	case "turn_context":
		if turn := c.resolveTurn(turnID); turn != nil {
			turn.Turn.Model = optional(o["model"])
			b.Turns = append(b.Turns, turn.Turn)
		}
	case "token_usage_record":
		c.PerResponseUsage = true
		key := str(o["response_id"])
		if key == "" && len(r.Ordinal) > 0 && string(r.Ordinal) != "null" {
			key = "ordinal:" + string(r.Ordinal)
		}
		emitUsage(readTokens(obj(o["usage"])), key, c.resolveTurn(turnID), b)
	case "response_item":
		c.responseItem(at, o, b)
	}
	if len(c.Turns.List) > 0 {
		b.Sessions = []model.Session{c.Session}
	}
}

func (c *checkpoint) event(at linefile.Location, r record, o object, t *time.Time, b *model.Batch) {
	turnID := str(o["turn_id"])
	switch str(o["type"]) {
	case "task_started":
		c.ensureTurn(turnID, timestamp(o, "started_at", time.Second, t), b)
	case "task_complete", "turn_aborted":
		if turn := c.resolveTurn(turnID); turn != nil && turn.Turn.End == model.TurnOpen {
			turn.Turn.End = model.TurnCompleted
			if str(o["type"]) == "turn_aborted" {
				turn.Turn.End = model.TurnInterrupted
			}
			if len(o["error"]) > 0 && string(o["error"]) != "null" {
				turn.Turn.End = model.TurnError
			}
			turn.Turn.EndedAt = timestamp(o, "completed_at", time.Second, t)
			b.Turns = append(b.Turns, turn.Turn)
		}
	case "item_completed":
		turn := c.resolveTurn(turnID)
		if turn == nil {
			turn = c.ensureTurn(turnID, t, b)
		}
		added, calls := len(b.Items), len(b.ToolCalls)
		c.LastReasoning = item(turn, &c.Seen, obj(o["item"]), timestamp(o, "completed_at_ms", time.Millisecond, t), b)
		c.rememberResults(b.ToolCalls[calls:])
		if c.PendingImagesAt != nil && !c.attachPending(at, b.Items[added:], b) {
			c.PendingImagesAt, c.pendingImages = nil, nil
		}
	case "token_count":
		if !c.PerResponseUsage {
			c.tokenCount(obj(o["info"]), r.Ordinal, c.resolveTurn(turnID), b)
		}
	}
}

func (c *checkpoint) responseItem(at linefile.Location, o object, b *model.Batch) {
	switch str(o["type"]) {
	case "message":
		if str(o["role"]) == "user" {
			c.userImages(o["content"], at.Offset, b)
		}
	case "function_call_output", "custom_tool_call_output":
		c.toolImages(str(o["call_id"]), o["output"], at.Offset, b)
	}
	if str(o["type"]) == "reasoning" && c.LastReasoning != nil {
		item := *c.LastReasoning
		encrypted := int64(len(str(o["encrypted_content"])))
		item.Bytes = encrypted
		if item.Text != nil {
			item.Bytes += int64(len(*item.Text))
		}
		b.Items = append(b.Items, item)
		c.LastReasoning = nil
	}
}

func (c *checkpoint) metadata(fileID string, o object, t *time.Time) {
	id := str(o["id"])
	if id == "" || c.OwnHeader {
		return
	}
	own := fileID == "" || id == fileID
	if !own && c.Session.Key.NativeID != "" {
		return
	}
	key := id
	if fileID != "" {
		key = fileID
	}
	c.OwnHeader = own
	c.Session = model.Session{Key: model.SessionKey{Agent: Agent, NativeID: key}, Cwd: optional(o["cwd"]), AgentVersion: optional(o["cli_version"]), StartedAt: assemble.Time(str(o["timestamp"]))}
	if c.Session.StartedAt == nil {
		c.Session.StartedAt = t
	}
	git := obj(o["git"])
	c.Session.Branch = optional(git["branch"])
	c.Session.Repo = optional(git["repository_url"])
	c.Session.ParentID = optional(obj(obj(obj(o["source"])["subagent"])["thread_spawn"])["parent_thread_id"])
	if c.Session.ParentID == nil {
		c.Session.ParentID = optional(o["parent_thread_id"])
	}
}
