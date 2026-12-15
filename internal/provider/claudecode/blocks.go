package claudecode

import (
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
func (c *checkpoint) assistantBlock(r record, part block, index int, offset int64, seq int, at *time.Time) {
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
		kind = model.ItemToolCall
	default:
		return
	}
	key := blockKey(r, index, offset)
	if part.Type == "tool_use" && part.ID != "" {
		key = "call:" + part.ID
	}
	hash := ""
	if kind != model.ItemToolCall {
		data, _ := json.Marshal(part)
		hash = digest(data)
	}
	old, exists := c.block(key)
	if exists && (old.Hash == hash || kind == model.ItemToolCall) {
		return
	}
	var hidden int64
	if part.Type == "redacted_thinking" {
		hidden = int64(len(part.Data))
	}
	var itemSeq int
	switch {
	case exists:
		seq, itemSeq = old.Turn, old.Item
		c.Replace(seq, itemSeq, kind, value, hidden, at)
	case kind == model.ItemToolCall:
		itemSeq = c.ToolCall(seq, part.ID, part.Name, assemble.CompactJSON(part.Input), at)
	default:
		itemSeq = c.Add(seq, kind, value, hidden, at)
	}
	c.setBlock(key, blockRef{Turn: seq, Item: itemSeq, Hash: hash})
}
func (c *checkpoint) result(r record, part block, at *time.Time) {
	key := "result:" + part.ToolUseID
	if part.ToolUseID == "" {
		return
	}
	contextSeq := c.contextTurn(r)
	if done, exists := c.block(key); exists {
		if contextSeq < 0 {
			contextSeq = done.Turn
		}
		c.anchor(r, contextSeq)
		return
	}
	seq := contextSeq
	if owner, ok := c.block("call:" + part.ToolUseID); ok && c.Awaits(owner.Turn, part.ToolUseID) {
		seq = owner.Turn
	}
	if seq < 0 {
		return
	}
	parts := contentBlocks(part.Content)
	itemSeq := c.ToolResult(seq, part.ToolUseID, c.persistedOutput(part.ToolUseID, blocksText(parts)), !part.IsError, nil, at)
	attachments(parts, c.Attacher(seq, itemSeq))
	c.setBlock(key, blockRef{Turn: seq, Item: itemSeq})
	if contextSeq < 0 {
		contextSeq = seq
	}
	c.anchor(r, contextSeq)
}
