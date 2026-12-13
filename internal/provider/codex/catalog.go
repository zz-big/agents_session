package codex

import (
	"encoding/json"
	"path/filepath"

	"asx/internal/model"
	"asx/internal/provider/linefile"
)

func recordKind(line []byte) (string, bool) {
	var r struct {
		Type    string `json:"type"`
		Payload struct {
			Type string `json:"type"`
			Item struct {
				Type string `json:"type"`
			} `json:"item"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return "", false
	}
	kind := r.Type
	if kind == "event_msg" || kind == "response_item" {
		kind += "/" + r.Payload.Type
	}
	if kind == "event_msg/item_completed" {
		kind += "/" + r.Payload.Item.Type
	}
	return kind, true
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

func (p *Provider) CatalogFor(ref model.SourceRef) (linefile.Catalog, linefile.Decoder, bool) {
	if filepath.Base(ref.Path) == "session_index.jsonl" {
		return linefile.Catalog{}, nil, false
	}
	return Catalog, decoder(ref.Path), true
}

func (p *Provider) Catalogs() []linefile.Catalog { return []linefile.Catalog{Catalog} }
