package kimi

import (
	"encoding/json"
	"strconv"
	"time"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type record struct {
	Type   string          `json:"type"`
	Time   json.RawMessage `json:"time"`
	Input  []part          `json:"input"`
	Reason string          `json:"reason"`
	Model  string          `json:"model"`
	Event  *event          `json:"event"`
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

func decodeRecord(line []byte) (record, string, bool) {
	var r record
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return record{}, "", false
	}
	if r.Type == loopEvent {
		if r.Event == nil || r.Event.Type == "" {
			return record{}, "", false
		}
		return r, loopEvent + "/" + r.Event.Type, true
	}
	return r, r.Type, true
}

func recordKind(line []byte) (string, bool) {
	_, kind, ok := decodeRecord(line)
	return kind, ok
}

var Catalog = linefile.Catalog{Kind: recordKind, Roles: map[string]linefile.Role{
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
	"llm.tools_snapshot":                    linefile.Ignored,
	"changeNotifier.snapshot":               linefile.Ignored,
	"profile.bind":                          linefile.Ignored,
	"environment.set_binding":               linefile.Ignored,
	"token_counting.measured":               linefile.Ignored,
	"token_counting.turn_recorded":          linefile.Ignored,
	"daimon.conversation.inlineUi.versions": linefile.Ignored,
}}

func (p *Provider) CatalogFor(ref model.SourceRef) (linefile.Catalog, linefile.Decoder, bool) {
	kind, ok := p.KindOf(ref)
	return Catalog, nil, ok && kind == wireSource
}

func (p *Provider) Catalogs() []linefile.Catalog { return []linefile.Catalog{Catalog} }

func recordTime(raw json.RawMessage) *time.Time {
	if len(raw) == 0 {
		return nil
	}
	if ms, err := strconv.ParseInt(string(raw), 10, 64); err == nil {
		if ms <= 0 {
			return nil
		}
		return new(time.UnixMilli(ms).UTC())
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
	return assemble.CompactJSON(raw)
}
