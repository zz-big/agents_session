package pi

import (
	"encoding/json"
	"errors"
	"strings"

	"asx/internal/provider/linefile"
)

type record struct {
	Type          string   `json:"type"`
	ID            string   `json:"id"`
	ParentID      string   `json:"parentId"`
	Timestamp     string   `json:"timestamp"`
	Cwd           string   `json:"cwd"`
	ParentSession string   `json:"parentSession"`
	Name          string   `json:"name"`
	Summary       string   `json:"summary"`
	Message       *message `json:"message"`
}

type message struct {
	Role          string          `json:"role"`
	Content       json.RawMessage `json:"content"`
	Model         string          `json:"model"`
	ResponseModel string          `json:"responseModel"`
	ResponseID    string          `json:"responseId"`
	StopReason    string          `json:"stopReason"`
	Usage         *usage          `json:"usage"`
	ToolCallID    string          `json:"toolCallId"`
	IsError       bool            `json:"isError"`
	DurationMs    *int64          `json:"durationMs"`
	Timestamp     int64           `json:"timestamp"`
}

type usage struct {
	Input      *int64 `json:"input"`
	Output     *int64 `json:"output"`
	CacheRead  *int64 `json:"cacheRead"`
	CacheWrite *int64 `json:"cacheWrite"`
}

type contentPart struct {
	Type              string          `json:"type"`
	Text              string          `json:"text"`
	Thinking          string          `json:"thinking"`
	ThinkingSignature string          `json:"thinkingSignature"`
	ID                string          `json:"id"`
	Name              string          `json:"name"`
	Arguments         json.RawMessage `json:"arguments"`
	Data              string          `json:"data"`
	MimeType          string          `json:"mimeType"`
}

var errRecord = errors.New("invalid Pi session record")

func (transcripts) Decode(line []byte) (record, string, error) {
	var r record
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return record{}, "", errRecord
	}
	kind := r.Type
	if r.Type == "message" && r.Message != nil && r.Message.Role != "" {
		kind = "message/" + r.Message.Role
	}
	return r, kind, nil
}

var Catalog = linefile.Catalog{
	Version: linefile.Field{Kind: "session", Path: "version"},
	Enums:   enums,
	Roles: map[string]linefile.Role{
		"session":            linefile.Handled,
		"session_info":       linefile.Handled,
		"compaction":         linefile.Handled,
		"message/user":       linefile.Handled,
		"message/assistant":  linefile.Handled,
		"message/toolResult": linefile.Handled,

		"model_change":          linefile.Ignored,
		"thinking_level_change": linefile.Ignored,
		"label":                 linefile.Ignored,
		"custom":                linefile.Ignored,
		"usage":                 linefile.Ignored,
		"message/system":        linefile.Ignored,

		"branch_summary":        linefile.Gap,
		"context_edit":          linefile.Gap,
		"custom_message":        linefile.Gap,
		"message/bashExecution": linefile.Gap,
		"message/hookMessage":   linefile.Gap,
	},
}

var enums = map[string]linefile.Enums{
	"message/user": {
		"message.content.type": {"text", "image"},
	},
	"message/assistant": {
		"message.content.type": {"text", "thinking", "toolCall"},
		"message.stopReason":   {"stop", "length", "toolUse", "error", "aborted"},
	},
	"message/toolResult": {
		"message.content.type": {"text", "image"},
	},
}

func decodeContent(raw json.RawMessage) (string, []contentPart) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, nil
	}
	var parts []contentPart
	if json.Unmarshal(raw, &parts) != nil {
		return "", nil
	}
	var texts []string
	for _, p := range parts {
		if p.Type == "text" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n\n"), parts
}
