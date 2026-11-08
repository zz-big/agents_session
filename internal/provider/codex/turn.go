package codex

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"asx/internal/model"
)

// turnState owns item numbering and deduplication for one turn. Tools keeps
// only pending calls; Seen is enough to ignore repeats after completion.
type turnState struct {
	Turn     model.Turn
	NextItem int
	Seen     map[string]struct{}
	Tools    map[string]model.ToolCall
}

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
func (c *turnState) add(kind model.ItemKind, value string, raw int64, t *time.Time, b *model.Batch) int {
	seq := c.NextItem
	c.NextItem++
	item := model.Item{Session: c.Turn.Session, TurnSeq: c.Turn.Seq, Seq: seq, Kind: kind, At: t, Bytes: raw}
	if value != "" {
		item.Text = &value
	}
	b.Items = append(b.Items, item)
	return seq
}
func (c *turnState) item(o object, t *time.Time, b *model.Batch) *model.Item {
	typ, id := str(o["type"]), str(o["id"])
	if id == "" {
		return nil
	}
	if c.Seen == nil {
		c.Seen = map[string]struct{}{}
	}
	if c.Tools == nil {
		c.Tools = map[string]model.ToolCall{}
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
		if _, ok := c.Seen[id]; ok {
			return nil
		}
		raw := int64(len(value))
		if kind == model.ItemReasoning {
			raw += int64(len(str(o["encrypted_content"])))
		}
		c.add(kind, value, raw, t, b)
		c.Seen[id] = struct{}{}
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
	c.tool(o, typ, id, t, b)
	return nil
}

func (c *turnState) tool(o object, typ, id string, t *time.Time, b *model.Batch) {
	call, exists := c.Tools[id]
	if !exists {
		if _, seen := c.Seen[id]; seen {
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
		seq := c.add(model.ItemToolCall, toolText(name+" "+args), int64(len(name+" "+args)), t, b)
		call = model.ToolCall{Session: c.Turn.Session, TurnSeq: c.Turn.Seq, ItemSeq: seq, NativeID: ptr(id), Name: name}
		if args != "" {
			call.ArgSummary = ptr(strings.ToValidUTF8(args[:min(512, len(args))], ""))
		}
	}
	status := strings.ToLower(str(o["status"]))
	finished := status == "completed" || status == "success" || status == "failed" || status == "error" || status == "declined"
	if finished && call.ResultItemSeq == nil {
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
		seq := c.add(model.ItemToolResult, toolText(value), int64(len(value)), t, b)
		call.ResultItemSeq = &seq
		ok := status == "completed" || status == "success"
		var code int
		if json.Unmarshal(o["exit_code"], &code) == nil {
			ok = ok && code == 0
		}
		call.OK = &ok
		d := obj(o["duration"])
		var secs, nanos int64
		if json.Unmarshal(d["secs"], &secs) == nil {
			_ = json.Unmarshal(d["nanos"], &nanos)
			duration := time.Duration(secs)*time.Second + time.Duration(nanos)
			call.Duration = &duration
		}
	}
	c.Seen[id] = struct{}{}
	if call.ResultItemSeq == nil {
		c.Tools[id] = call
	} else {
		delete(c.Tools, id)
	}
	b.ToolCalls = append(b.ToolCalls, call)
}

// Only tool text is bounded; prompts, answers and reasoning remain complete.
func toolText(value string) string {
	if len(value) > 64<<10 {
		return strings.ToValidUTF8(value[:64<<10], "")
	}
	return value
}
