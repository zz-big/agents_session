package codex

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider/assemble"
)

func text(v json.RawMessage) string {
	if len(v) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	var a []json.RawMessage
	if json.Unmarshal(v, &a) == nil {
		var parts []string
		for _, v := range a {
			if s := text(v); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	}
	o := obj(v)
	if s := str(o["text"]); s != "" {
		return s
	}
	return ""
}
func (c *checkpoint) item(seq int, o object, t *time.Time) (*reasoning, int) {
	typ, id := str(o["type"]), str(o["id"])
	if id == "" {
		return nil, -1
	}
	value := text(o["content"])
	kind := model.ItemKind("")
	switch typ {
	case "UserMessage":
		kind = model.ItemUserMessage
	case "AgentMessage":
		kind = model.ItemAssistantMessage
	case "Reasoning":
		kind = model.ItemReasoning
		value = text(o["summary_text"])
		if value == "" {
			value = text(o["raw_content"])
		}
	case "ContextCompaction":
		kind = model.ItemCompaction
		value = "Context compacted"
	}
	if kind != "" {
		if c.Done.has(seq, id) {
			return nil, -1
		}
		var hidden int64
		if kind == model.ItemReasoning {
			hidden = int64(len(str(o["encrypted_content"])))
		}
		itemSeq := c.Add(seq, kind, value, hidden, t)
		c.Done.mark(seq, id)
		switch kind {
		case model.ItemReasoning:
			return &reasoning{Turn: seq, Item: itemSeq, Text: value, At: t}, -1
		case model.ItemUserMessage:
			return nil, itemSeq
		}
		return nil, -1
	}
	switch typ {
	case "CommandExecution", "McpToolCall", "FileChange", "WebSearch", "CollabAgentToolCall":
		c.tool(seq, o, typ, id, t)
	}
	return nil, -1
}

func (c *checkpoint) tool(seq int, o object, typ, id string, t *time.Time) {
	if !c.Awaits(seq, id) {
		if c.Done.has(seq, id) {
			return
		}
		name, args := toolCall(typ, o)
		c.ToolCall(seq, id, name, args, t)
	}
	status := strings.ToLower(str(o["status"]))
	finished := status == "completed" || status == "success" || status == "failed" || status == "error" || status == "declined" || typ == "WebSearch" && status == ""
	if finished {
		value, failed := toolOutput(typ, o)
		ok := (status == "completed" || status == "success" || status == "") && !failed
		var code int
		if json.Unmarshal(o["exit_code"], &code) == nil {
			ok = ok && code == 0
		}
		var duration *time.Duration
		d := obj(o["duration"])
		var secs, nanos int64
		if json.Unmarshal(d["secs"], &secs) == nil {
			_ = json.Unmarshal(d["nanos"], &nanos)
			v := time.Duration(secs)*time.Second + time.Duration(nanos)
			duration = &v
		}
		paired := id != "" && c.Awaits(seq, id)
		result := c.ToolResult(seq, id, value, ok, duration, t)
		if paired {
			c.rememberResult(id, seq, result)
		}
	}
	c.Done.mark(seq, id)
}

func toolCall(typ string, o object) (name, args string) {
	switch typ {
	case "CommandExecution":
		return "command", assemble.CompactJSON(o["command"])
	case "McpToolCall":
		return str(o["server"]) + "/" + str(o["tool"]), assemble.CompactJSON(o["arguments"])
	case "FileChange":
		return typ, assemble.CompactJSON(o["changes"])
	case "WebSearch":
		if len(o["action"]) > 0 {
			return typ, assemble.CompactJSON(o["action"])
		}
		return typ, assemble.CompactJSON(o["query"])
	case "CollabAgentToolCall":
		call := map[string]json.RawMessage{}
		for _, k := range []string{"prompt", "receiver_thread_ids"} {
			if len(o[k]) > 0 && string(o[k]) != "null" {
				call[k] = o[k]
			}
		}
		raw, _ := json.Marshal(call)
		if tool := str(o["tool"]); tool != "" {
			return tool, assemble.CompactJSON(raw)
		}
		return typ, assemble.CompactJSON(raw)
	}
	return typ, assemble.CompactJSON(o["arguments"])
}

func toolOutput(typ string, o object) (value string, failed bool) {
	switch typ {
	case "McpToolCall":
		if msg := str(obj(o["error"])["message"]); msg != "" {
			return msg, true
		}
		result := obj(o["result"])
		var isError bool
		_ = json.Unmarshal(result["isError"], &isError)
		if v := text(result["content"]); v != "" || len(result["content"]) > 0 {
			return v, isError
		}
	case "WebSearch":
		var results []struct{ Title, URL, Snippet string }
		_ = json.Unmarshal(o["results"], &results)
		var parts []string
		for _, r := range results {
			head := strings.TrimSpace(r.Title + " " + r.URL)
			parts = append(parts, strings.TrimSpace(head+"\n"+r.Snippet))
		}
		return strings.Join(parts, "\n\n"), false
	case "CollabAgentToolCall":
		if states := obj(o["agents_states"]); len(states) > 0 {
			return assemble.CompactJSON(o["agents_states"]), false
		}
		return text(o["result"]), false
	}
	value = str(o["aggregated_output"])
	if value == "" {
		value = str(o["stdout"])
	}
	if value == "" {
		value = text(o["result"])
		if value == "" {
			value = assemble.CompactJSON(o["result"])
		}
	}
	return value + str(o["stderr"]), false
}

type seenItems map[string]struct{}

func seenKey(turn int, id string) string { return strconv.Itoa(turn) + "/" + id }

func (s *seenItems) mark(turn int, id string) {
	if *s == nil {
		*s = seenItems{}
	}
	(*s)[seenKey(turn, id)] = struct{}{}
}

func (s seenItems) has(turn int, id string) bool { _, ok := s[seenKey(turn, id)]; return ok }
