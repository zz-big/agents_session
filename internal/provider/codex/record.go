package codex

import (
	"encoding/json"
	"time"

	"asx/internal/provider/linefile"
)

func recordKind(line []byte) (string, bool) {
	var r record
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return "", false
	}
	return kindOf(r.Type, obj(r.Payload)), true
}

func kindOf(typ string, payload object) string {
	kind := typ
	if kind == "event_msg" || kind == "response_item" {
		kind += "/" + str(payload["type"])
	}
	if kind == "event_msg/item_completed" {
		kind += "/" + str(obj(payload["item"])["type"])
	}
	return kind
}

var Catalog = linefile.Catalog{Kind: recordKind, Roles: map[string]linefile.Role{
	"session_meta":                                 linefile.Handled,
	"turn_context":                                 linefile.Handled,
	"token_usage_record":                           linefile.Handled,
	"event_msg/task_started":                       linefile.Handled,
	"event_msg/task_complete":                      linefile.Handled,
	"event_msg/turn_aborted":                       linefile.Handled,
	"event_msg/token_count":                        linefile.Handled,
	"event_msg/item_completed/UserMessage":         linefile.Handled,
	"event_msg/item_completed/AgentMessage":        linefile.Handled,
	"event_msg/item_completed/Reasoning":           linefile.Handled,
	"event_msg/item_completed/ContextCompaction":   linefile.Handled,
	"event_msg/item_completed/CommandExecution":    linefile.Handled,
	"event_msg/item_completed/McpToolCall":         linefile.Handled,
	"event_msg/item_completed/FileChange":          linefile.Handled,
	"event_msg/item_completed/WebSearch":           linefile.Handled,
	"event_msg/item_completed/CollabAgentToolCall": linefile.Handled,
	"event_msg/item_completed/SubAgentActivity":    linefile.Ignored,
	"event_msg/*":                                  linefile.Ignored,
	"response_item/message":                        linefile.Handled,
	"response_item/reasoning":                      linefile.Handled,
	"response_item/function_call_output":           linefile.Handled,
	"response_item/custom_tool_call_output":        linefile.Handled,
	"response_item/*":                              linefile.Ignored,
	"compacted":                                    linefile.Ignored,
	"world_state":                                  linefile.Ignored,
	"inter_agent_communication_metadata":           linefile.Ignored,
	"thread_settings_applied":                      linefile.Ignored,
}}

type record struct {
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
	Timestamp string          `json:"timestamp"`
	Ordinal   json.RawMessage `json:"ordinal"`
}

type object map[string]json.RawMessage

func obj(v json.RawMessage) object { var o object; _ = json.Unmarshal(v, &o); return o }

func str(v json.RawMessage) string { var s string; _ = json.Unmarshal(v, &s); return s }

func optional(v json.RawMessage) *string {
	if s := str(v); s != "" {
		return &s
	}
	return nil
}

func timestamp(o object, key string, unit time.Duration, fallback *time.Time) *time.Time {
	var n int64
	if json.Unmarshal(o[key], &n) == nil && n > 0 {
		if unit == time.Second {
			return new(time.Unix(n, 0).UTC())
		}
		return new(time.UnixMilli(n).UTC())
	}
	return fallback
}

func number(o object, key string) *int64 {
	var n *int64
	if json.Unmarshal(o[key], &n) != nil {
		return nil
	}
	return n
}
