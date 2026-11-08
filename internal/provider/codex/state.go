package codex

import (
	"time"

	"asx/internal/model"
	"asx/internal/repoid"
)

// ensureTurn creates one stable sequence for a native turn ID. Referring to
// an existing turn never changes which turn receives untagged events.
func (c *checkpoint) ensureTurn(id string, t *time.Time, b *model.Batch) *turnState {
	if c.TurnStates == nil {
		c.TurnStates = make(map[string]*turnState)
	}
	if turn := c.TurnStates[id]; turn != nil {
		return turn
	}
	turn := &turnState{Turn: model.Turn{Session: c.Session.Key, Seq: len(c.TurnStates), NativeID: ptr(id), StartedAt: t, End: model.TurnOpen}, Seen: make(map[string]struct{}), Tools: make(map[string]model.ToolCall)}
	c.TurnStates[id] = turn
	b.Turns = append(b.Turns, turn.Turn)
	return turn
}

// Explicit IDs take precedence. Only events without an ID use the current
// turn; an unknown explicit ID must not mutate an unrelated turn.
func (c *checkpoint) resolveTurn(id string) *turnState {
	if id == "" {
		id = c.CurrentTurn
	}
	return c.TurnStates[id]
}

func (c *checkpoint) consume(r record, b *model.Batch) {
	o, t := obj(r.Payload), at(r.Timestamp)
	if r.Type == "session_meta" {
		c.metadata(o, t)
		return
	}
	if c.Session.Key.NativeID == "" {
		return
	}
	if t != nil && (c.Session.LastActiveAt == nil || t.After(*c.Session.LastActiveAt)) {
		c.Session.LastActiveAt = t
	}
	turnID := str(o["turn_id"])
	switch r.Type {
	case "event_msg":
		switch str(o["type"]) {
		case "task_started":
			c.ensureTurn(turnID, timestamp(o, "started_at", time.Second, t), b)
			c.CurrentTurn = turnID
		case "task_complete", "turn_aborted":
			if turn := c.resolveTurn(turnID); turn != nil {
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
				c.CurrentTurn = turnID
			}
			c.LastReasoning = turn.item(obj(o["item"]), timestamp(o, "completed_at_ms", time.Millisecond, t), b)
		case "token_count":
			if !c.Records {
				c.tokenCount(obj(o["info"]), r.Ordinal, c.resolveTurn(turnID), b)
			}
		}
	case "turn_context":
		if turn := c.resolveTurn(turnID); turn != nil {
			turn.Turn.Model = optional(o["model"])
			b.Turns = append(b.Turns, turn.Turn)
		}
	case "token_usage_record":
		c.Records = true
		key := str(o["response_id"])
		if key == "" && len(r.Ordinal) > 0 && string(r.Ordinal) != "null" {
			key = "ordinal:" + string(r.Ordinal)
		}
		emitUsage(readTokens(obj(o["usage"])), key, c.resolveTurn(turnID), b)
	case "response_item":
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
	if len(c.TurnStates) > 0 {
		b.Sessions = []model.Session{c.Session}
	}
}

// metadata reads a session_meta header. Each rollout file is one session,
// identified by the thread id in its file name: a forked subagent's file
// starts with its own header and then copies its parent's, and a resumed
// rollout repeats the original session's id in a new file. Taking any other
// header's id would write one file's turns over another session's. The
// session's metadata comes from the header for the file's own id; until that
// appears, the first header is provisional, and copies after it are ignored.
func (c *checkpoint) metadata(o object, t *time.Time) {
	id := str(o["id"])
	if id == "" || c.OwnHeader {
		return
	}
	own := c.fileID == "" || id == c.fileID
	if !own && c.Session.Key.NativeID != "" {
		return
	}
	key := id
	if c.fileID != "" {
		key = c.fileID
	}
	c.OwnHeader = own
	c.Session = model.Session{Key: model.SessionKey{Agent: Agent, NativeID: key}, Cwd: optional(o["cwd"]), AgentVersion: optional(o["cli_version"]), StartedAt: at(str(o["timestamp"]))}
	if c.Session.StartedAt == nil {
		c.Session.StartedAt = t
	}
	git := obj(o["git"])
	c.Session.Branch = optional(git["branch"])
	c.Session.Repo = optional(git["repository_url"])
	if c.Session.Repo != nil {
		if id, ok := repoid.Canonical(*c.Session.Repo); ok {
			c.Session.RepoID = &id
		}
	}
	c.Session.ParentID = optional(obj(obj(obj(o["source"])["subagent"])["thread_spawn"])["parent_thread_id"])
	if c.Session.ParentID == nil {
		c.Session.ParentID = optional(o["parent_thread_id"])
	}
}
