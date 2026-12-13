// Copyright (c) 2026 Kenn Software LLC, MIT License.
package claudecode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"asx/internal/model"
	"asx/internal/provider/assemble"
)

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
		kind, value = model.ItemToolCall, assemble.CallText(part.Name, compactJSON(part.Input))
	default:
		return
	}
	key := blockKey(r, index, offset)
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
	var hidden int64
	if part.Type == "redacted_thinking" {
		hidden = int64(len(part.Data))
	}
	b.Items = append(b.Items, assemble.Item(c.Turns[seq].Turn, itemSeq, kind, value, hidden, at))
	c.Blocks[key] = blockRef{Turn: seq, Item: itemSeq, Hash: hash}
	if kind == model.ItemToolCall && part.ID != "" {
		c.Turns[seq].Call(part.ID, part.Name, compactJSON(part.Input), itemSeq, b)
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
	seq := contextSeq
	linked := false
	if owner, ok := c.Blocks["call:"+part.ToolUseID]; ok && c.Turns[owner.Turn].Awaits(part.ToolUseID) {
		seq, linked = owner.Turn, true
	}
	if seq < 0 {
		return
	}
	parts := contentBlocks(part.Content)
	itemSeq := c.Turns[seq].Add(model.ItemToolResult, blocksText(parts), 0, at, b)
	c.attachments(parts, seq, itemSeq, b)
	c.Blocks[key] = blockRef{Turn: seq, Item: itemSeq}
	if linked {
		c.Turns[seq].Result(part.ToolUseID, itemSeq, !part.IsError, nil, b)
	}
	if contextSeq < 0 {
		contextSeq = seq
	}
	c.anchor(r, contextSeq)
}
