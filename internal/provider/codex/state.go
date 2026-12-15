package codex

import (
	"encoding/json"
	"time"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

func (c *checkpoint) resolveTurn(id string) (int, bool) {
	if id == "" {
		return c.Current, c.Current >= 0
	}
	return c.Find(id)
}

func (c *checkpoint) consume(at linefile.Location, r record, o object) {
	t := assemble.Time(r.Timestamp)
	if r.Type == "session_meta" {
		c.metadata(rolloutID(at.Ref.Path), o, t)
		return
	}
	if c.Session.Key.NativeID == "" || c.inherited(r.Ordinal) {
		return
	}
	c.Seen(t)
	turnID := str(o["turn_id"])
	if c.PendingImagesAt != nil && !awaitsUserMessage(r.Type, o) {
		c.PendingImagesAt, c.pendingImages = nil, nil
	}
	switch r.Type {
	case "event_msg":
		c.event(at, r, o, t)
	case "turn_context":
		if seq, ok := c.resolveTurn(turnID); ok {
			c.SetModel(seq, str(o["model"]))
		}
	case "token_usage_record":
		c.PerResponseUsage = true
		key := str(o["response_id"])
		if key == "" && len(r.Ordinal) > 0 && string(r.Ordinal) != "null" {
			key = "ordinal:" + string(r.Ordinal)
		}
		seq, ok := c.resolveTurn(turnID)
		if !ok && turnID != "" {
			seq, _ = c.Ensure(turnID, t)
			ok = true
		}
		c.emitUsage(readTokens(obj(o["usage"])), key, seq, ok)
	case "response_item":
		c.responseItem(at, o)
	}
}

func (c *checkpoint) inherited(ordinal json.RawMessage) bool {
	var n int64
	return c.InheritedBefore > 0 && json.Unmarshal(ordinal, &n) == nil && n < c.InheritedBefore
}

func (c *checkpoint) event(at linefile.Location, r record, o object, t *time.Time) {
	turnID := str(o["turn_id"])
	switch str(o["type"]) {
	case "task_started":
		c.OutputImages = outputImages{}
		c.Ensure(turnID, timestamp(o, "started_at", time.Second, t))
	case "task_complete", "turn_aborted":
		if seq, ok := c.resolveTurn(turnID); ok && c.Turns[seq].Turn.End == model.TurnOpen {
			end := model.TurnCompleted
			if str(o["type"]) == "turn_aborted" {
				end = model.TurnInterrupted
			}
			if len(o["error"]) > 0 && string(o["error"]) != "null" {
				end = model.TurnError
			}
			c.Finish(seq, end, timestamp(o, "completed_at", time.Second, t))
		}
	case "item_completed":
		seq, ok := c.resolveTurn(turnID)
		if !ok {
			seq, _ = c.Ensure(turnID, t)
		}
		var user int
		c.LastReasoning, user = c.item(at, seq, obj(o["item"]), timestamp(o, "completed_at_ms", time.Millisecond, t))
		if c.PendingImagesAt != nil {
			if user >= 0 {
				c.attachPending(at, seq, user)
			}
			c.PendingImagesAt, c.pendingImages = nil, nil
		}
	case "token_count":
		if !c.PerResponseUsage {
			seq, ok := c.resolveTurn(turnID)
			c.tokenCount(obj(o["info"]), r.Ordinal, seq, ok)
		}
	}
}

func (c *checkpoint) responseItem(at linefile.Location, o object) {
	switch str(o["type"]) {
	case "message":
		if str(o["role"]) == "user" {
			c.userImages(o["content"], at.Offset)
		}
	case "function_call_output", "custom_tool_call_output":
		c.toolImages(str(o["call_id"]), o["output"], at.Offset)
	}
	if str(o["type"]) == "reasoning" && c.LastReasoning != nil {
		r := c.LastReasoning
		c.Replace(r.Turn, r.Item, model.ItemReasoning, r.Text, int64(len(str(o["encrypted_content"]))), r.At)
		c.LastReasoning = nil
	}
}

func (c *checkpoint) metadata(fileID string, o object, t *time.Time) {
	id := str(o["id"])
	if id == "" {
		return
	}
	if c.Settled {
		if id != fileID && c.HistoryStart != nil {
			c.InheritedBefore = *c.HistoryStart
		}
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
	if own {
		c.HistoryStart = number(o, "subagent_history_start_ordinal")
		c.Settle()
	}
	c.SetKey(key)
	git := obj(o["git"])
	parent := str(obj(obj(obj(o["source"])["subagent"])["thread_spawn"])["parent_thread_id"])
	if parent == "" {
		parent = str(o["parent_thread_id"])
	}
	c.Describe(assemble.Meta{Cwd: str(o["cwd"]), Parent: parent, Branch: str(git["branch"]), Repo: str(git["repository_url"]), Version: str(o["cli_version"])})
	started := assemble.Time(str(o["timestamp"]))
	if started == nil {
		started = t
	}
	c.Seen(started)
}
