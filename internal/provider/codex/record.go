package codex

import (
	"encoding/json"
	"errors"
	"time"

	"asx/internal/provider/linefile"
)

var errRollout = errors.New("invalid rollout record")

type rolloutLine struct {
	record record
	object object
}

func (rollouts) Decode(line []byte) (rolloutLine, string, error) {
	var r record
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return rolloutLine{}, "", errRollout
	}
	o := obj(r.Payload)
	return rolloutLine{r, o}, kindOf(r.Type, o), nil
}

func kindOf(typ string, payload object) string {
	kind := typ
	if kind == "event_msg" || kind == "response_item" {
		kind += "/" + str(payload["type"])
	}
	if kind == "event_msg/item_completed" {
		item := obj(payload["item"])
		kind += "/" + str(item["type"])
		if str(item["type"]) == "Extension" {
			kind += "/" + str(item["kind"])
		}
	}
	return kind
}

const imageGeneration = "image_gen.generation"

var Catalog = linefile.Catalog{Version: linefile.Field{Kind: "session_meta", Path: "payload.cli_version"}, Enums: enums, Roles: map[string]linefile.Role{
	"session_meta":                                          linefile.Handled,
	"turn_context":                                          linefile.Handled,
	"token_usage_record":                                    linefile.Handled,
	"event_msg/task_started":                                linefile.Handled,
	"event_msg/task_complete":                               linefile.Handled,
	"event_msg/turn_aborted":                                linefile.Handled,
	"event_msg/token_count":                                 linefile.Handled,
	"event_msg/item_completed/UserMessage":                  linefile.Handled,
	"event_msg/item_completed/AgentMessage":                 linefile.Handled,
	"event_msg/item_completed/Reasoning":                    linefile.Handled,
	"event_msg/item_completed/ContextCompaction":            linefile.Handled,
	"event_msg/item_completed/CommandExecution":             linefile.Handled,
	"event_msg/item_completed/McpToolCall":                  linefile.Handled,
	"event_msg/item_completed/FileChange":                   linefile.Handled,
	"event_msg/item_completed/WebSearch":                    linefile.Handled,
	"event_msg/item_completed/CollabAgentToolCall":          linefile.Handled,
	"event_msg/item_completed/ImageView":                    linefile.Handled,
	"event_msg/item_completed/Extension/" + imageGeneration: linefile.Handled,
	"response_item/message":                                 linefile.Handled,
	"response_item/reasoning":                               linefile.Handled,
	"response_item/function_call_output":                    linefile.Handled,
	"response_item/custom_tool_call_output":                 linefile.Handled,

	"event_msg/item_completed/SubAgentActivity":      linefile.Ignored,
	"event_msg/item_completed/Extension/clock.sleep": linefile.Ignored,
	"event_msg/thread_goal_updated":                  linefile.Ignored,
	"event_msg/thread_settings_applied":              linefile.Ignored,
	"event_msg/raw_response_completed":               linefile.Ignored,
	"response_item/additional_tools":                 linefile.Ignored,
	"response_item/compaction":                       linefile.Ignored,
	"response_item/context_compaction":               linefile.Ignored,
	"response_item/configuration_update":             linefile.Ignored,
	"response_item/tool_search_call":                 linefile.Ignored,
	"response_item/tool_search_output":               linefile.Ignored,
	"response_item/web_search_call":                  linefile.Ignored,
	"compacted":                                      linefile.Ignored,
	"world_state":                                    linefile.Ignored,
	"retained_context":                               linefile.Ignored,
	"security_risk_score":                            linefile.Ignored,
	"dynamic_tools_updated":                          linefile.Ignored,
	"inter_agent_communication_metadata":             linefile.Ignored,

	"response_item/function_call":                   linefile.Gap,
	"response_item/custom_tool_call":                linefile.Gap,
	"response_item/local_shell_call":                linefile.Gap,
	"response_item/agent_message":                   linefile.Gap,
	"response_item/image_generation_call":           linefile.Gap,
	"inter_agent_communication":                     linefile.Gap,
	"realtime_item":                                 linefile.Gap,
	"event_msg/thread_rolled_back":                  linefile.Gap,
	"event_msg/item_completed/Extension/web.search": linefile.Gap,
	"event_msg/item_completed/DynamicToolCall":      linefile.Gap,
	"event_msg/item_completed/FunctionCallOutput":   linefile.Gap,
	"event_msg/item_completed/Plan":                 linefile.Gap,
	"event_msg/item_completed/HookPrompt":           linefile.Gap,
	"event_msg/item_completed/EnteredReviewMode":    linefile.Gap,
	"event_msg/item_completed/ExitedReviewMode":     linefile.Gap,
	"event_msg/item_completed/ImageGeneration":      linefile.Gap,
	"event_msg/user_message":                        linefile.Gap,
	"event_msg/agent_message":                       linefile.Gap,
	"event_msg/agent_reasoning":                     linefile.Gap,
	"event_msg/agent_reasoning_raw_content":         linefile.Gap,
	"event_msg/entered_review_mode":                 linefile.Gap,
	"event_msg/exited_review_mode":                  linefile.Gap,
	"event_msg/patch_apply_end":                     linefile.Gap,
	"event_msg/context_compacted":                   linefile.Gap,
	"event_msg/mcp_tool_call_end":                   linefile.Gap,
	"event_msg/web_search_end":                      linefile.Gap,
	"event_msg/image_generation_end":                linefile.Gap,
	"event_msg/sub_agent_activity":                  linefile.Gap,
}}

var enums = map[string]linefile.Enums{
	"event_msg/turn_aborted":                                {"payload.reason": {"interrupted", "replaced", "review_ended", "budget_limited"}},
	"event_msg/item_completed/CommandExecution":             {"payload.item.status": {"in_progress", "completed", "failed", "declined"}},
	"event_msg/item_completed/McpToolCall":                  {"payload.item.status": {"inProgress", "completed", "failed"}},
	"event_msg/item_completed/FileChange":                   {"payload.item.status": {"completed", "failed", "declined"}},
	"event_msg/item_completed/CollabAgentToolCall":          {"payload.item.status": {"in_progress", "completed", "failed", "interrupted"}},
	"event_msg/item_completed/Extension/" + imageGeneration: {"payload.item.status": {"in_progress", "completed", "failed"}},
}

type record struct {
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
	Timestamp string          `json:"timestamp"`
	Ordinal   json.RawMessage `json:"ordinal"`
}

type object map[string]json.RawMessage

func obj(v json.RawMessage) object { var o object; _ = json.Unmarshal(v, &o); return o }

func str(v json.RawMessage) string { var s string; _ = json.Unmarshal(v, &s); return s }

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
