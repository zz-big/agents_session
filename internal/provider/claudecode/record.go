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

func (transcripts) Decode(line []byte) (record, string, error) {
	var header recordHeader
	if json.Unmarshal(line, &header) != nil || header.Type == "" {
		return record{}, "", errRecord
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
			return record{recordHeader: header}, kind, nil
		}
	}
	switch header.Type {
	case "user", "assistant", "system", "custom-title", "attachment":
		var r record
		if json.Unmarshal(line, &r) != nil {
			return record{}, "", errRecord
		}
		return r, kind, nil
	default:
		return record{recordHeader: header}, kind, nil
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

var Catalog = linefile.Catalog{Version: linefile.Field{Kind: "user", Path: "version"}, Enums: enums, Roles: map[string]linefile.Role{
	"user":                               linefile.Handled,
	"assistant":                          linefile.Handled,
	"system":                             linefile.Handled,
	"custom-title":                       linefile.Handled,
	"attachment/queued_command":          linefile.Handled,
	"attachment/agent_listing_delta":     linefile.Ignored,
	"attachment/auto_mode":               linefile.Ignored,
	"attachment/command_permissions":     linefile.Ignored,
	"attachment/compact_file_reference":  linefile.Ignored,
	"attachment/credential_org":          linefile.Ignored,
	"attachment/date":                    linefile.Ignored,
	"attachment/deferred_tools_delta":    linefile.Ignored,
	"attachment/deferred_tools_record":   linefile.Ignored,
	"attachment/edited_text_file":        linefile.Ignored,
	"attachment/environment":             linefile.Ignored,
	"attachment/hook_additional_context": linefile.Ignored,
	"attachment/hook_success":            linefile.Ignored,
	"attachment/instructions":            linefile.Ignored,
	"attachment/invoked_skills":          linefile.Ignored,
	"attachment/mcp_instructions_delta":  linefile.Ignored,
	"attachment/model":                   linefile.Ignored,
	"attachment/nested_memory":           linefile.Ignored,
	"attachment/prompt_snapshot":         linefile.Ignored,
	"attachment/read_truncation_notice":  linefile.Ignored,
	"attachment/remote_session_change":   linefile.Ignored,
	"attachment/session_context":         linefile.Ignored,
	"attachment/silent_turn_reminder":    linefile.Ignored,
	"attachment/skill_listing":           linefile.Ignored,
	"attachment/task_status":             linefile.Ignored,
	"attachment/thinking_drop":           linefile.Ignored,
	"attachment/total_tokens_reminder":   linefile.Ignored,
	"attachment/file":                    linefile.Gap,
	"agent-name":                         linefile.Ignored,
	"api-request":                        linefile.Ignored,
	"api-request-blob":                   linefile.Ignored,
	"api-request-shape":                  linefile.Ignored,
	"api-request-route":                  linefile.Ignored,
	"atis-latch":                         linefile.Ignored,
	"cost-state":                         linefile.Ignored,
	"data-flow-records":                  linefile.Ignored,
	"denial-counts":                      linefile.Ignored,
	"derived-from":                       linefile.Ignored,
	"file-history-delta":                 linefile.Ignored,
	"file-history-snapshot":              linefile.Ignored,
	"last-prompt":                        linefile.Ignored,
	"mode":                               linefile.Ignored,
	"pr-link":                            linefile.Ignored,
	"queue-operation":                    linefile.Ignored,
	"relocated":                          linefile.Ignored,
	"tools-used":                         linefile.Ignored,
	"worktree-state":                     linefile.Ignored,
}}

var enums = map[string]linefile.Enums{
	"user": {
		"origin.kind":                  {"human", "peer", "task-notification"},
		"message.content.type":         {"text", "image", "document", "tool_result"},
		"message.content.content.type": {"text", "image", "document", "tool_reference"},
	},
	"assistant": {
		"message.stop_reason":  {"end_turn", "stop_sequence", "tool_use"},
		"message.content.type": {"text", "thinking", "redacted_thinking", "tool_use"},
	},
	"system": {"subtype": {"api_error", "compact_boundary", "informational", "local_command", "stop_hook_summary", "subagent_file_changes"}},
	"attachment/queued_command": {
		"attachment.origin.kind": {"coordinator", "human", "peer", "task-notification"},
		"attachment.prompt.type": {"text", "image"},
	},
}
