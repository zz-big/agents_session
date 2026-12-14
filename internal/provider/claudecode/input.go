// Copyright (c) 2026 Kenn Software LLC, MIT License.
package claudecode

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider/assemble"
)

func queuedInput(r record) record {
	q := r.Attachment
	r.Message.Content = q.Prompt
	r.IsMeta = r.IsMeta || q.IsMeta
	if q.Origin.Kind != "" {
		r.Origin = q.Origin
	}
	if assemble.Time(r.Timestamp) == nil {
		r.Timestamp = q.Timestamp
	}
	return r
}

func (c *checkpoint) user(r record, offset int64, at *time.Time, b *model.Batch) {
	if r.IsMeta || r.Origin.Kind == "peer" || (r.Type == "attachment" && r.Origin.Kind != "" && r.Origin.Kind != "human") {
		return
	}
	blocks := contentBlocks(r.Message.Content)
	if r.IsCompactSummary {
		if t := c.Turns.Active(); t != nil {
			t.Add(model.ItemCompaction, blocksText(blocks), 0, at, b)
			c.anchor(r, c.Turns.Current)
		}
		return
	}
	if r.IsVisibleInTranscriptOnly {
		return
	}
	hasResults := false
	for _, part := range blocks {
		if part.Type == "tool_result" {
			hasResults = true
			c.result(r, part, at, b)
		}
	}
	if hasResults {
		return
	}
	value := blocksText(blocks)
	if strings.HasPrefix(trimEnvelope(value), "[Request interrupted") {
		c.interruptTurn(c.contextTurn(r), at, b)
		return
	}
	value, class := classifyPromptText(value)
	if class == promptInjected {
		return
	}
	attached := false
	for _, part := range blocks {
		if _, ok := attachmentKind(part); ok {
			attached = true
		}
	}
	if value == "" && !attached {
		return
	}
	if seq, item, created := c.startInput(r, offset, value, at, b); created {
		attachments(blocks, c.Turns.List[seq].Attacher(item, b))
	}
}

func inputIDs(r record, offset int64) []string {
	var ids []string
	if q := r.Attachment; q != nil {
		if q.SourceUUID != "" {
			ids = append(ids, "uuid:"+q.SourceUUID)
		}
		if q.DeliveryID != "" {
			ids = append(ids, "delivery:"+q.DeliveryID)
		}
	}
	if r.UUID != "" {
		ids = append(ids, "uuid:"+r.UUID)
	}
	if r.DeliveryID != "" {
		ids = append(ids, "delivery:"+r.DeliveryID)
	}
	if r.PromptID != "" {
		ids = append(ids, "prompt:"+r.PromptID)
	}
	if len(ids) == 0 {
		ids = append(ids, fmt.Sprintf("offset:%d", offset))
	}
	return ids
}
func (c *checkpoint) startInput(r record, offset int64, value string, at *time.Time, b *model.Batch) (int, int, bool) {
	ids := inputIDs(r, offset)
	seq, item, created := -1, -1, false
	for _, id := range ids {
		if existing, ok := c.Inputs[id]; ok {
			if seq >= 0 && seq != existing {
				b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: strconv.FormatInt(offset, 10), Code: model.DiagnosticIdentityConflict, Message: "conflicting Claude input identities"})
				return seq, item, false
			}
			seq = existing
		}
	}
	if seq < 0 {
		if t := c.Turns.Active(); t != nil && t.Turn.End == model.TurnOpen {
			t.Turn.End = model.TurnUnknown
			b.Turns = append(b.Turns, t.Turn)
		}
		seq = c.newTurn(r, at, model.TurnOpen)
		item, created = c.Turns.List[seq].Add(model.ItemUserMessage, value, 0, at, b), true
		b.Turns = append(b.Turns, c.Turns.List[seq].Turn)
	} else if c.Turns.List[seq].Turn.NativeID == nil && r.PromptID != "" {
		c.Turns.List[seq].Turn.NativeID = new(r.PromptID)
		b.Turns = append(b.Turns, c.Turns.List[seq].Turn)
	}
	for _, id := range ids {
		c.Inputs[id] = seq
	}
	c.anchor(r, seq)
	if q := r.Attachment; q != nil && q.SourceUUID != "" {
		c.Anchors[q.SourceUUID] = seq
	}
	return seq, item, created
}
