package pi

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type transcripts struct{ p *Provider }

func (t transcripts) Start(ref model.SourceRef) (*checkpoint, error) {
	id, ok := t.p.sessionID(ref)
	if !ok {
		return nil, fmt.Errorf("pi: invalid source %s: %w", ref.Path, provider.ErrBroken)
	}
	return newCheckpoint(id), nil
}

func (transcripts) Resume(c *checkpoint) bool { return c.consistent() }

func (transcripts) Translate(at linefile.Location, c *checkpoint, r record) error {
	c.consume(r, at.Offset)
	return nil
}

func (c *checkpoint) consume(r record, offset int64) {
	if r.Type == "session" {
		c.header(r)
		return
	}
	if seq := c.contextTurn(r); seq >= 0 {
		c.anchor(r, seq)
	}
	at := assemble.Time(r.Timestamp)
	switch r.Type {
	case "session_info":
		c.Seen(at)
		if title := strings.TrimSpace(r.Name); title != "" {
			c.Titled = true
			c.Title(title)
		}
	case "compaction":
		c.compaction(r, at)
	case "message":
		if r.Message == nil {
			return
		}
		if mat := assemble.Millis(r.Message.Timestamp); mat != nil {
			at = mat
		}
		switch r.Message.Role {
		case "user":
			c.user(r, offset, at)
		case "assistant":
			c.assistant(r, offset, at)
		case "toolResult":
			c.toolResult(r, offset, at)
		}
	}
}

func (c *checkpoint) header(r record) {
	if c.Settled {
		return
	}
	c.Settle()
	if r.ID != "" && r.ID != c.Session.Key.NativeID {
		c.Diagnose("session_id", model.DiagnosticIdentityConflict, fmt.Sprintf("session header names %q, file names %q", r.ID, c.Session.Key.NativeID))
	}
	c.SetCwd(r.Cwd)
	if parent := parentSessionID(r.ParentSession); parent != "" {
		c.SetParent(parent)
	}
	c.Seen(assemble.Time(r.Timestamp))
}

func (c *checkpoint) contextTurn(r record) int {
	if seq, ok := c.Anchors.get(r.ID); r.ID != "" && ok {
		return seq
	}
	if seq, ok := c.Anchors.get(r.ParentID); r.ParentID != "" && ok {
		return seq
	}
	return c.Current
}

func (c *checkpoint) anchor(r record, seq int) {
	if r.ID != "" {
		c.Anchors.set(r.ID, seq)
	}
}

func (c *checkpoint) compaction(r record, at *time.Time) {
	seq := c.contextTurn(r)
	if seq < 0 {
		seq = c.Begin(at, r.ID)
	}
	c.anchor(r, seq)
	text := strings.TrimSpace(r.Summary)
	if text == "" {
		text = "Context compacted"
	}
	c.Add(seq, model.ItemCompaction, text, 0, at)
}

func (c *checkpoint) user(r record, offset int64, at *time.Time) {
	if c.Active() {
		c.Finish(c.Current, model.TurnUnknown, nil)
	}
	seq := c.Begin(at, r.ID)
	c.anchor(r, seq)
	text, parts := decodeContent(r.Message.Content)
	if !c.Titled {
		if title := fallbackTitle(text); title != "" {
			c.Titled = true
			c.Title(title)
		}
	}
	itemSeq := c.Add(seq, model.ItemUserMessage, text, 0, at)
	attachImages(parts, c.Attacher(seq, itemSeq), keyPrefix(r.ID, offset))
}

const maxFallbackTitleRunes = 80

func fallbackTitle(text string) string {
	s := strings.Join(strings.Fields(text), " ")
	runes := []rune(s)
	if len(runes) > maxFallbackTitleRunes {
		return string(runes[:maxFallbackTitleRunes])
	}
	return s
}

func (c *checkpoint) assistant(r record, offset int64, at *time.Time) {
	m := r.Message
	seq := c.contextTurn(r)
	if seq < 0 {
		seq = c.Begin(at, r.ID)
	}
	c.anchor(r, seq)
	modelName := m.Model
	if m.ResponseModel != "" {
		modelName = m.ResponseModel
	}
	c.SetModel(seq, modelName)
	_, parts := decodeContent(m.Content)
	for _, part := range parts {
		switch part.Type {
		case "text":
			if part.Text != "" {
				c.Add(seq, model.ItemAssistantMessage, part.Text, 0, at)
			}
		case "thinking":
			hidden := int64(len(part.ThinkingSignature))
			if part.Thinking != "" || hidden > 0 {
				c.Add(seq, model.ItemReasoning, part.Thinking, hidden, at)
			}
		case "toolCall":
			if part.Name != "" {
				c.ToolCall(seq, part.ID, part.Name, assemble.CompactJSON(part.Arguments), at)
				if part.ID != "" {
					c.Calls.set(part.ID, seq)
				}
			}
		}
	}
	if u := m.Usage; u != nil && (u.Input != nil || u.Output != nil || u.CacheRead != nil || u.CacheWrite != nil) {
		usageKey := m.ResponseID
		if usageKey == "" {
			usageKey = keyPrefix(r.ID, offset)
		}
		c.Usage(seq, usageKey, assemble.Tokens{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite})
	}
	switch m.StopReason {
	case "stop":
		c.Finish(seq, model.TurnCompleted, at)
	case "error":
		c.Finish(seq, model.TurnError, at)
	case "aborted":
		c.Finish(seq, model.TurnInterrupted, at)
	case "toolUse":
	case "":
		c.Unknown(linefile.MissingValue("message/assistant", "message.stopReason"))
	default:
		c.Finish(seq, model.TurnUnknown, at)
	}
}

func (c *checkpoint) toolResult(r record, offset int64, at *time.Time) {
	m := r.Message
	seq, ok := c.Calls.get(m.ToolCallID)
	if !ok || m.ToolCallID == "" {
		seq = c.contextTurn(r)
	}
	if seq < 0 || !c.Has(seq) {
		return
	}
	c.anchor(r, seq)
	if !c.Awaits(seq, m.ToolCallID) {
		return
	}
	var dur *time.Duration
	if m.DurationMs != nil && *m.DurationMs >= 0 {
		dur = new(time.Duration(*m.DurationMs) * time.Millisecond)
	}
	text, parts := decodeContent(m.Content)
	itemSeq := c.ToolResult(seq, m.ToolCallID, text, !m.IsError, dur, at)
	attachImages(parts, c.Attacher(seq, itemSeq), keyPrefix(r.ID, offset))
}

func keyPrefix(id string, offset int64) string {
	if id != "" {
		return id
	}
	return strconv.FormatInt(offset, 10)
}

func attachImages(parts []contentPart, attach *assemble.Attacher, prefix string) {
	for position, part := range parts {
		if part.Type == "image" {
			v, err := inlineImage(part)
			attach.Add(fmt.Sprintf("attachment:%s:%d", prefix, position), v, err)
		}
	}
}

func inlineImage(part contentPart) (model.Attachment, error) {
	if part.Data == "" {
		return model.Attachment{}, errors.New("image without data")
	}
	data, err := base64.StdEncoding.DecodeString(part.Data)
	if err != nil {
		return model.Attachment{}, errors.New("invalid base64 image data")
	}
	return assemble.Attachment(model.AttachmentImage, part.MimeType, data), nil
}
