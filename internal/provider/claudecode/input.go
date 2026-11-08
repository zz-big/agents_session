// Copyright (c) 2026 Kenn Software LLC, MIT License.
// Queue extraction adapted from agentsview internal/parser/claude.go.
// See THIRD_PARTY_NOTICES.md; incremental identities and routing are local.
package claudecode

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
)

// queuedInput normalizes an inline queue delivery into the same input path
// as user records. Nested provenance is authoritative when it is present.
func queuedInput(r record) record {
	q := r.Attachment
	r.Message.Content = q.Prompt
	r.IsMeta = r.IsMeta || q.IsMeta
	if q.Origin.Kind != "" {
		r.Origin = q.Origin
	}
	if recordTime(r.Timestamp) == nil {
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
		if c.Current >= 0 {
			c.Turns[c.Current].add(model.ItemCompaction, blocksText(blocks), at, b)
			c.anchor(r, c.Current)
		}
		return
	}
	if r.IsVisibleInTranscriptOnly {
		return
	}
	// Tool results never create a user turn, even when a record also carries
	// explanatory text. Resolve each call separately rather than using order.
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
	for _, part := range blocks {
		if part.Type == "image" {
			if value != "" {
				value += "\n"
			}
			value += "[image]"
		}
	}
	if value == "" {
		return
	}
	c.startInput(r, offset, value, at, b)
}

// Input identities are independent of content. The same input may be delivered
// through a queued attachment and a user record; equal text with distinct
// identities is two real inputs. Offset is the stable last resort for old files.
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
func (c *checkpoint) startInput(r record, offset int64, value string, at *time.Time, b *model.Batch) {
	ids := inputIDs(r, offset)
	seq := -1
	for _, id := range ids {
		if existing, ok := c.Inputs[id]; ok {
			if seq >= 0 && seq != existing {
				// Contradictory native identities must not merge two real
				// inputs or redirect later deliveries to an arbitrary turn.
				b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: strconv.FormatInt(offset, 10), Message: "conflicting Claude input identities"})
				return
			}
			seq = existing
		}
	}
	if seq < 0 {
		if c.Current >= 0 && c.Turns[c.Current].Turn.End == model.TurnOpen {
			c.Turns[c.Current].Turn.End = model.TurnUnknown
			b.Turns = append(b.Turns, c.Turns[c.Current].Turn)
		}
		seq = c.newTurn(r, at, model.TurnOpen)
		c.Turns[seq].add(model.ItemUserMessage, value, at, b)
		b.Turns = append(b.Turns, c.Turns[seq].Turn)
	} else if c.Turns[seq].Turn.NativeID == nil && r.PromptID != "" {
		// A user mirror can supply a promptId missing from the queued delivery.
		c.Turns[seq].Turn.NativeID = pointer(r.PromptID)
		b.Turns = append(b.Turns, c.Turns[seq].Turn)
	}
	for _, id := range ids {
		c.Inputs[id] = seq
	}
	c.anchor(r, seq)
	if q := r.Attachment; q != nil && q.SourceUUID != "" {
		c.Anchors[q.SourceUUID] = seq
	}
}
