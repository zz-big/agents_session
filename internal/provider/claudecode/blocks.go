// Copyright (c) 2026 Kenn Software LLC, MIT License.
// Adapted from agentsview internal/parser/claude.go. See THIRD_PARTY_NOTICES.md.
package claudecode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"asx/internal/model"
)

// blockKey uses native response/block identity where available. Older records
// use their UUID and local block position; byte offset is the deterministic
// last resort, so equal text in two distinct blocks is never deduplicated.
func blockKey(r record, index int, offset int64) string {
	if r.Message.ID != "" && r.APIBlockIndex != nil {
		return fmt.Sprintf("response:%s:%d:%d", r.Message.ID, *r.APIBlockIndex, index)
	}
	if r.UUID != "" {
		return fmt.Sprintf("uuid:%s:%d", r.UUID, index)
	}
	return fmt.Sprintf("offset:%d:%d", offset, index)
}
func compactJSON(raw json.RawMessage) string {
	var out bytes.Buffer
	if json.Compact(&out, raw) != nil {
		return ""
	}
	return out.String()
}
func (c *checkpoint) assistantBlock(r record, part block, index int, offset int64, seq int, at *time.Time, b *model.Batch) {
	var kind model.ItemKind
	var value string
	switch part.Type {
	case "text":
		kind, value = model.ItemAssistantMessage, part.Text
	case "thinking":
		kind, value = model.ItemReasoning, part.Thinking
	case "redacted_thinking":
		kind = model.ItemReasoning
	case "tool_use":
		kind, value = model.ItemToolCall, part.Name+" "+compactJSON(part.Input)
	default:
		return
	}
	key := blockKey(r, index, offset)
	// A repeated tool_use has its own native identity even on older files
	// without apiBlockIndex, and must not replace an existing result link.
	if part.Type == "tool_use" && part.ID != "" {
		key = "call:" + part.ID
	}
	data, _ := json.Marshal(part)
	hash := blockHash(data)
	old, exists := c.Blocks[key]
	if exists && old.Hash == hash {
		return
	}
	if exists && kind == model.ItemToolCall {
		return
	}
	itemSeq := old.Item
	if !exists {
		itemSeq = c.Turns[seq].NextItem
		c.Turns[seq].NextItem++
	}
	b.Items = append(b.Items, makeItem(c.Turns[seq].Turn, itemSeq, kind, value, at))
	if part.Type == "redacted_thinking" {
		b.Items[len(b.Items)-1].Bytes = int64(len(part.Data))
	}
	c.Blocks[key] = blockRef{Turn: seq, Item: itemSeq, Hash: hash}
	if kind == model.ItemToolCall && part.ID != "" {
		call := model.ToolCall{Session: c.Session.Key, TurnSeq: seq, ItemSeq: itemSeq, NativeID: pointer(part.ID), Name: part.Name}
		if args := compactJSON(part.Input); args != "" {
			call.ArgSummary = pointer(boundedText(args, 512))
		}
		c.Turns[seq].Pending[part.ID] = call
		b.ToolCalls = append(b.ToolCalls, call)
	}
}
func (c *checkpoint) result(r record, part block, at *time.Time, b *model.Batch) {
	key := "result:" + part.ToolUseID
	if part.ToolUseID == "" {
		return
	}
	contextSeq := c.contextTurn(r)
	if done, exists := c.Blocks[key]; exists {
		if contextSeq < 0 {
			contextSeq = done.Turn
		}
		c.anchor(r, contextSeq)
		return
	}
	// Calls can outlive the current turn. The owning call determines the
	// result's turn so ResultItemSeq always names an item in that same turn.
	seq := contextSeq
	var call model.ToolCall
	linked := false
	if owner, ok := c.Blocks["call:"+part.ToolUseID]; ok {
		if pending, ok := c.Turns[owner.Turn].Pending[part.ToolUseID]; ok {
			seq, call, linked = owner.Turn, pending, true
		}
	}
	if seq < 0 {
		return
	}
	value := contentText(part.Content)
	itemSeq := c.Turns[seq].add(model.ItemToolResult, value, at, b)
	c.Blocks[key] = blockRef{Turn: seq, Item: itemSeq}
	if linked {
		call.ResultItemSeq = pointer(itemSeq)
		call.OK = pointer(!part.IsError)
		b.ToolCalls = append(b.ToolCalls, call)
		delete(c.Turns[seq].Pending, part.ToolUseID)
	}
	if contextSeq < 0 {
		contextSeq = seq
	}
	c.anchor(r, contextSeq)
}
