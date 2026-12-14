package claudecode

import (
	"encoding/json"
	"strings"
	"unicode"

	"asx/internal/provider/linefile"
)

type recordHeader struct {
	Type        string `json:"type"`
	UUID        string `json:"uuid"`
	ParentUUID  string `json:"parentUuid"`
	IsSidechain bool   `json:"isSidechain"`
}

type record struct {
	recordHeader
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
	Title     string          `json:"title"`
	Source    *blockSource    `json:"source"`
}

type blockSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

func decodeRecord(line []byte) (record, string, bool) {
	var header recordHeader
	if json.Unmarshal(line, &header) != nil || header.Type == "" {
		return record{}, "", false
	}
	kind := header.Type
	if header.Type == "attachment" {
		var event struct {
			Attachment json.RawMessage `json:"attachment"`
		}
		var subtype struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &event) == nil {
			_ = json.Unmarshal(event.Attachment, &subtype)
		}
		kind += "/" + subtype.Type
		if subtype.Type != "queued_command" {
			return record{recordHeader: header}, kind, true
		}
	}
	switch header.Type {
	case "user", "assistant", "system", "custom-title", "attachment":
		var r record
		if json.Unmarshal(line, &r) != nil {
			return record{}, "", false
		}
		return r, kind, true
	default:
		return record{recordHeader: header}, kind, true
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

func blocksText(blocks []block) string {
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func trimEnvelope(value string) string {
	return strings.TrimLeftFunc(value, func(r rune) bool { return r == '\uFEFF' || unicode.IsSpace(r) })
}

type promptClass uint8

const (
	promptEmpty promptClass = iota
	promptAccepted
	promptInjected
)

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
	if strings.HasPrefix(text, "<command-name>") || strings.HasPrefix(text, "<command-message>") {
		command, ok := commandText(text)
		if !ok {
			return "", promptInjected
		}
		return command, promptAccepted
	}
	if !stripped {
		return value, promptAccepted
	}
	return text, promptAccepted
}

func commandText(text string) (string, bool) {
	name := strings.TrimSpace(tagged(text, "command-name"))
	if name == "" {
		return "", false
	}
	if args := strings.TrimSpace(tagged(text, "command-args")); args != "" {
		return name + " " + args, true
	}
	return name, true
}

func tagged(text, tag string) string {
	_, rest, ok := strings.Cut(text, "<"+tag+">")
	if !ok {
		return ""
	}
	value, _, ok := strings.Cut(rest, "</"+tag+">")
	if !ok {
		return ""
	}
	return value
}

func recordKind(line []byte) (string, bool) {
	_, kind, ok := decodeRecord(line)
	return kind, ok
}

var Catalog = linefile.Catalog{Kind: recordKind, Roles: map[string]linefile.Role{
	"user":                      linefile.Handled,
	"assistant":                 linefile.Handled,
	"system":                    linefile.Handled,
	"custom-title":              linefile.Handled,
	"attachment/queued_command": linefile.Handled,
	"attachment/*":              linefile.Ignored,
	"agent-name":                linefile.Ignored,
	"api-request":               linefile.Ignored,
	"api-request-blob":          linefile.Ignored,
	"api-request-shape":         linefile.Ignored,
	"atis-latch":                linefile.Ignored,
	"cost-state":                linefile.Ignored,
	"file-history-delta":        linefile.Ignored,
	"file-history-snapshot":     linefile.Ignored,
	"last-prompt":               linefile.Ignored,
	"mode":                      linefile.Ignored,
	"pr-link":                   linefile.Ignored,
	"queue-operation":           linefile.Ignored,
	"relocated":                 linefile.Ignored,
	"tools-used":                linefile.Ignored,
	"worktree-state":            linefile.Ignored,
}}
