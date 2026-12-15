package kimi

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type record struct {
	Type   string          `json:"type"`
	Time   json.RawMessage `json:"time"`
	Input  []part          `json:"input"`
	Origin struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Reason string `json:"reason"`
	Model  string `json:"model"`
	Event  *event `json:"event"`
}

type event struct {
	Type         string          `json:"type"`
	TurnID       string          `json:"turnId"`
	Part         *part           `json:"part"`
	ToolCallID   string          `json:"toolCallId"`
	Name         string          `json:"name"`
	Args         json.RawMessage `json:"args"`
	Result       *toolResult     `json:"result"`
	FinishReason string          `json:"finishReason"`
	MessageID    string          `json:"messageId"`
	UUID         string          `json:"uuid"`
	Usage        *usage          `json:"usage"`
}

type part struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	Think string `json:"think"`
}

type toolResult struct {
	Output  json.RawMessage `json:"output"`
	IsError bool            `json:"isError"`
}

type usage struct {
	InputOther         *int64 `json:"inputOther"`
	Output             *int64 `json:"output"`
	InputCacheRead     *int64 `json:"inputCacheRead"`
	InputCacheCreation *int64 `json:"inputCacheCreation"`
}

const loopEvent = "context.append_loop_event"

func (transcripts) Decode(line []byte) (record, string, error) {
	var r record
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return record{}, "", errRecord
	}
	if r.Type == loopEvent {
		if r.Event == nil || r.Event.Type == "" {
			return record{}, "", errRecord
		}
		return r, loopEvent + "/" + r.Event.Type, nil
	}
	return r, r.Type, nil
}

var Catalog = linefile.Catalog{Version: linefile.Field{Kind: "metadata", Path: "protocol_version"}, Enums: enums, Roles: map[string]linefile.Role{
	"turn.prompt":                           linefile.Handled,
	"turn.steer":                            linefile.Handled,
	"turn.cancel":                           linefile.Handled,
	"turn.ended":                            linefile.Handled,
	"llm.request":                           linefile.Handled,
	loopEvent + "/content.part":             linefile.Handled,
	loopEvent + "/tool.call":                linefile.Handled,
	loopEvent + "/tool.result":              linefile.Handled,
	loopEvent + "/step.end":                 linefile.Handled,
	loopEvent + "/step.begin":               linefile.Ignored,
	"context.append_message":                linefile.Ignored,
	"usage.record":                          linefile.Ignored,
	"prompt.completed":                      linefile.Ignored,
	"metadata":                              linefile.Ignored,
	"config.update":                         linefile.Ignored,
	"permission.set_mode":                   linefile.Ignored,
	"tools.register_user_tool":              linefile.Ignored,
	"tools.set_active_tools":                linefile.Ignored,
	"tools.update_store":                    linefile.Ignored,
	"tools.settled":                         linefile.Ignored,
	"tool_select.initialized":               linefile.Ignored,
	"tool_select.tools_changed":             linefile.Ignored,
	"file_history.checkpoint":               linefile.Ignored,
	"file_history.tracked":                  linefile.Ignored,
	"llm.tools_snapshot":                    linefile.Ignored,
	"changeNotifier.snapshot":               linefile.Ignored,
	"profile.bind":                          linefile.Ignored,
	"environment.set_binding":               linefile.Ignored,
	"token_counting.measured":               linefile.Ignored,
	"token_counting.turn_recorded":          linefile.Ignored,
	"daimon.conversation.inlineUi.versions": linefile.Ignored,
	"prompt.aborted":                        linefile.Ignored,
	"full_compaction.begin":                 linefile.Ignored,
	"full_compaction.cancel":                linefile.Ignored,
	"full_compaction.complete":              linefile.Ignored,
	"cron.add":                              linefile.Ignored,
	"cron.cursor":                           linefile.Ignored,
	"cron.delete":                           linefile.Ignored,
	"goal.create":                           linefile.Ignored,
	"goal.update":                           linefile.Ignored,
	"goal.clear":                            linefile.Ignored,
	"interruptionReminder.recorded":         linefile.Ignored,
	"interruptionReminder.requested":        linefile.Ignored,
	"mcp.server_failed":                     linefile.Ignored,
	"mcp.server_failure_resolved":           linefile.Ignored,
	"mcp.tools_discovered":                  linefile.Ignored,
	"permission.record_approval_result":     linefile.Ignored,
	"plan_mode.enter":                       linefile.Ignored,
	"plan_mode.cancel":                      linefile.Ignored,
	"plan_mode.exit":                        linefile.Ignored,
	"plugin.session_start":                  linefile.Ignored,
	"swarm_mode.enter":                      linefile.Ignored,
	"swarm_mode.exit":                       linefile.Ignored,
	"tower_mode.enter":                      linefile.Ignored,
	"tower_mode.exit":                       linefile.Ignored,
	"tools.reset_active_tools":              linefile.Ignored,
	"tools.unregister_user_tool":            linefile.Ignored,

	"context.apply_compaction": linefile.Gap,
	"context.clear":            linefile.Gap,
	"context.undo":             linefile.Gap,
	"forked":                   linefile.Gap,
	"interaction.request":      linefile.Gap,
	"interaction.resolved":     linefile.Gap,
	"plan.revision":            linefile.Gap,
	"prompt.steered":           linefile.Gap,
	"subagent.spawned":         linefile.Gap,
	"subagent.started":         linefile.Gap,
	"subagent.completed":       linefile.Gap,
	"subagent.failed":          linefile.Gap,
	"subagent.cancelled":       linefile.Gap,
	"task.started":             linefile.Gap,
	"task.terminated":          linefile.Gap,
}}

var (
	typedOrigins     = []string{"user", "skill_activation", "plugin_command", "shell_command"}
	automaticOrigins = []string{"injection", "compaction_summary", "system_trigger", "task", "cron_job", "cron_missed", "hook_result", "retry"}
	inputs           = linefile.Enums{"input.type": {"text"}, "origin.kind": slices.Concat(typedOrigins, automaticOrigins)}
)

var enums = map[string]linefile.Enums{
	"turn.prompt":               inputs,
	"turn.steer":                inputs,
	"turn.ended":                {"reason": {"completed", "cancelled", "failed", "blocked"}},
	loopEvent + "/content.part": {"event.part.type": {"text", "think"}},
	loopEvent + "/tool.result":  {"event.result.output.type": {"text", "image_url"}},
	loopEvent + "/step.end":     {"event.finishReason": {"tool_use", "end_turn", "max_tokens", "filtered", "paused", "other", "interrupted", "error"}},
}

func recordTime(raw json.RawMessage) *time.Time {
	if len(raw) == 0 {
		return nil
	}
	if ms, err := strconv.ParseInt(string(raw), 10, 64); err == nil {
		return assemble.Millis(ms)
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	return assemble.Time(s)
}

func outputText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []part
	if json.Unmarshal(raw, &parts) == nil {
		var texts []string
		for _, p := range parts {
			if p.Type == "text" {
				texts = append(texts, p.Text)
			}
		}
		return strings.Join(texts, "\n")
	}
	return assemble.CompactJSON(raw)
}
