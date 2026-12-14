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
func item(c *assemble.Turn, seen *seenItems, o object, t *time.Time, b *model.Batch) *model.Item {
	typ, id := str(o["type"]), str(o["id"])
	if id == "" {
		return nil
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
		if seen.has(c.Turn.Seq, id) {
			return nil
		}
		var hidden int64
		if kind == model.ItemReasoning {
			hidden = int64(len(str(o["encrypted_content"])))
		}
		c.Add(kind, value, hidden, t, b)
		seen.mark(c.Turn.Seq, id)
		if kind == model.ItemReasoning {
			v := b.Items[len(b.Items)-1]
			return &v
		}
		return nil
	}
	switch typ {
	case "CommandExecution", "McpToolCall", "FileChange", "WebSearch", "CollabAgentToolCall":
	default:
		return nil
	}
	tool(c, seen, o, typ, id, t, b)
	return nil
}

func tool(c *assemble.Turn, seen *seenItems, o object, typ, id string, t *time.Time, b *model.Batch) {
	if !c.Awaits(id) {
		if seen.has(c.Turn.Seq, id) {
			return
		}
		args := assemble.CompactJSON(o["arguments"])
		name := typ
		if typ == "CommandExecution" {
			name = "command"
			args = assemble.CompactJSON(o["command"])
		}
		if typ == "McpToolCall" {
			name = str(o["server"]) + "/" + str(o["tool"])
		}
		if typ == "FileChange" {
			args = assemble.CompactJSON(o["changes"])
		}
		c.ToolCall(id, name, args, t, b)
	}
	status := strings.ToLower(str(o["status"]))
	finished := status == "completed" || status == "success" || status == "failed" || status == "error" || status == "declined"
	if finished {
		value := str(o["aggregated_output"])
		if value == "" {
			value = str(o["stdout"])
		}
		if value == "" {
			value = text(o["result"])
			if value == "" {
				value = assemble.CompactJSON(o["result"])
			}
		}
		value += str(o["stderr"])
		seq := c.Add(model.ItemToolResult, value, 0, t, b)
		ok := status == "completed" || status == "success"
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
		c.Result(id, seq, ok, duration, b)
	}
	seen.mark(c.Turn.Seq, id)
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
