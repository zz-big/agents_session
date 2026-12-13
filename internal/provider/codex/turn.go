package codex

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider/assemble"
)

type turnState = assemble.Turn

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
func compact(v json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, v) == nil {
		return b.String()
	}
	return ""
}
func item(c *turnState, o object, t *time.Time, b *model.Batch) *model.Item {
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
		if c.HasSeen(id) {
			return nil
		}
		var hidden int64
		if kind == model.ItemReasoning {
			hidden = int64(len(str(o["encrypted_content"])))
		}
		c.Add(kind, value, hidden, t, b)
		c.MarkSeen(id)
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
	tool(c, o, typ, id, t, b)
	return nil
}

func tool(c *turnState, o object, typ, id string, t *time.Time, b *model.Batch) {
	if !c.Awaits(id) {
		if c.HasSeen(id) {
			return
		}
		args := compact(o["arguments"])
		name := typ
		if typ == "CommandExecution" {
			name = "command"
			args = compact(o["command"])
		}
		if typ == "McpToolCall" {
			name = str(o["server"]) + "/" + str(o["tool"])
		}
		if typ == "FileChange" {
			args = compact(o["changes"])
		}
		c.Call(id, name, args, c.Add(model.ItemToolCall, assemble.CallText(name, args), 0, t, b), b)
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
				value = compact(o["result"])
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
	c.MarkSeen(id)
}
