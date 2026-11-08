// Copyright (c) 2026 Kenn Software LLC, MIT License.
// Adapted from agentsview internal/parser/claude.go. See THIRD_PARTY_NOTICES.md.
package claudecode

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"
)

// recordHeader carries ancestry independently of the payload schema. Unknown
// record and attachment types can still be parents of later model responses.
type recordHeader struct {
	Type        string `json:"type"`
	UUID        string `json:"uuid"`
	ParentUUID  string `json:"parentUuid"`
	IsSidechain bool   `json:"isSidechain"`
}

// Records and blocks decode only fields used by the unified model. In
// particular, image payloads, thinking signatures and tool attachments are
// neither retained in cursors nor read from sidecar files.
type record struct {
	recordHeader
	SessionID                 string         `json:"sessionId"`
	PromptID                  string         `json:"promptId"`
	DeliveryID                string         `json:"deliveryId"`
	Attachment                *queuedCommand `json:"attachment"`
	APIBlockIndex             *int           `json:"apiBlockIndex"`
	Timestamp                 string         `json:"timestamp"`
	Cwd                       string         `json:"cwd"`
	GitBranch                 string         `json:"gitBranch"`
	Version                   string         `json:"version"`
	IsMeta                    bool           `json:"isMeta"`
	IsCompactSummary          bool           `json:"isCompactSummary"`
	IsVisibleInTranscriptOnly bool           `json:"isVisibleInTranscriptOnly"`
	CustomTitle               string         `json:"customTitle"`
	Subtype                   string         `json:"subtype"`
	Origin                    origin         `json:"origin"`
	Message                   message        `json:"message"`
}
type origin struct {
	Kind string `json:"kind"`
}

// queuedCommand is inline JSONL metadata, not an external tool attachment.
// Keep only prompt identity and classification; never retain the prompt body
// in a cursor or traverse attachment files.
type queuedCommand struct {
	Type       string          `json:"type"`
	Prompt     json.RawMessage `json:"prompt"`
	SourceUUID string          `json:"source_uuid"`
	DeliveryID string          `json:"delivery_id"`
	IsMeta     bool            `json:"isMeta"`
	Origin     origin          `json:"origin"`
	Timestamp  string          `json:"timestamp"`
}
type message struct {
	ID         string          `json:"id"`
	Model      string          `json:"model"`
	Content    json.RawMessage `json:"content"`
	StopReason string          `json:"stop_reason"`
	Usage      tokenUsage      `json:"usage"`
}
type tokenUsage struct {
	Input      *int64 `json:"input_tokens"`
	Output     *int64 `json:"output_tokens"`
	CacheRead  *int64 `json:"cache_read_input_tokens"`
	CacheWrite *int64 `json:"cache_creation_input_tokens"`
}
type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
	Data      string          `json:"data"`
}

// Unknown record types are opaque metadata. Their unrelated fields must not
// cause diagnostics merely because they have a different JSON shape.
func decodeRecord(line []byte) (record, bool) {
	var header recordHeader
	if json.Unmarshal(line, &header) != nil || header.Type == "" {
		return record{}, false
	}
	// Inspect only the subtype of attachment metadata. Unknown attachments
	// remain opaque even if their payload has a different JSON shape.
	if header.Type == "attachment" {
		var event struct {
			Attachment json.RawMessage `json:"attachment"`
		}
		var subtype struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &event) != nil || json.Unmarshal(event.Attachment, &subtype) != nil || subtype.Type != "queued_command" {
			return record{recordHeader: header}, true
		}
	}
	switch header.Type {
	case "user", "assistant", "system", "custom-title", "attachment":
		var r record
		if json.Unmarshal(line, &r) != nil {
			return record{}, false
		}
		return r, true
	default:
		return record{recordHeader: header}, true
	}
}
func contentBlocks(raw json.RawMessage) []block {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []block{{Type: "text", Text: s}}
	}
	var blocks []block
	_ = json.Unmarshal(raw, &blocks)
	return blocks
}
func contentText(raw json.RawMessage) string { return blocksText(contentBlocks(raw)) }
func blocksText(blocks []block) string {
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}
func pointer[T any](v T) *T { return &v }
func recordTime(value string) *time.Time {
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil
	}
	return pointer(t.UTC().Truncate(time.Millisecond))
}
func trimEnvelope(value string) string {
	return strings.TrimLeftFunc(value, func(r rune) bool { return r == '\uFEFF' || unicode.IsSpace(r) })
}

// Empty text can accompany a real image input; a known injected envelope
// cannot. Keep these outcomes distinct so images cannot undo provenance.
type promptClass uint8

const (
	promptEmpty promptClass = iota
	promptAccepted
	promptInjected
)

// User text may start with reminders followed by a real prompt. Strip only
// complete leading reminder envelopes; a standalone reminder is not input.
func classifyPromptText(value string) (text string, class promptClass) {
	text = trimEnvelope(value)
	stripped := false
	for strings.HasPrefix(text, "<system-reminder>") {
		end := strings.Index(text, "</system-reminder>")
		if end < 0 {
			return "", promptInjected
		}
		text = trimEnvelope(text[end+len("</system-reminder>"):])
		stripped = true
	}
	for _, prefix := range []string{"<local-command-", "<task-notification>", "<cross-session-message", "[Request interrupted", "This session is being continued", "Stop hook feedback:"} {
		if strings.HasPrefix(text, prefix) {
			return "", promptInjected
		}
	}
	if text == "" {
		return "", promptEmpty
	}
	if !stripped {
		return value, promptAccepted
	}
	return text, promptAccepted
}
