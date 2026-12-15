package deepseek

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"asx/internal/provider/linefile"
)

type record struct {
	Type      string          `json:"type"`
	Time      int64           `json:"time"`
	ID        string          `json:"id"`
	Cwd       string          `json:"cwd"`
	CreatedAt int64           `json:"createdAt"`
	Data      json.RawMessage `json:"data"`
}

type turnData struct {
	Turn   int `json:"turn"`
	Reason *struct {
		Kind string `json:"kind"`
	} `json:"reason"`
}

type part struct {
	Type       string `json:"type"`
	Text       string `json:"text"`
	Attachment *struct {
		ID        string `json:"attachmentId"`
		MediaType string `json:"mediaType"`
		Name      string `json:"name"`
	} `json:"attachment"`
}

type message struct {
	Content []part `json:"content"`
	Source  struct {
		Kind  string `json:"kind"`
		Model string `json:"model"`
	} `json:"source"`
	ToolCallID string `json:"toolCallId"`
	IsError    bool   `json:"isError"`
	ID         string `json:"id"`
}

type assistantData struct {
	Message message `json:"message"`
	Usage   *struct {
		InputTokens      *int64 `json:"inputTokens"`
		OutputTokens     *int64 `json:"outputTokens"`
		CacheReadTokens  *int64 `json:"cacheReadTokens"`
		CacheWriteTokens *int64 `json:"cacheWriteTokens"`
	} `json:"usage"`
}

type toolCallData struct {
	CallID    string `json:"callId"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type toolResultData struct {
	Message message `json:"message"`
}

type jobData struct {
	StartedAt  int64 `json:"startedAt"`
	FinishedAt int64 `json:"finishedAt"`
	ToolCall   struct {
		CallID string `json:"callId"`
	} `json:"toolCall"`
}

type titleData struct {
	Title string `json:"title"`
}

type headerData struct {
	Header struct {
		Config struct {
			Model string `json:"model"`
		} `json:"config"`
	} `json:"header"`
}

func (transcripts) Decode(line []byte) (record, string, error) {
	var r record
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return record{}, "", errRecord
	}
	return r, r.Type, nil
}

var Catalog = linefile.Catalog{Version: linefile.Field{Kind: "session", Path: "version"}, Enums: enums, Roles: map[string]linefile.Role{
	"session":                                linefile.Handled,
	"turn/start":                             linefile.Handled,
	"turn/end":                               linefile.Handled,
	"user/message":                           linefile.Handled,
	"assistant/message":                      linefile.Handled,
	"tool/call":                              linefile.Handled,
	"tool/result":                            linefile.Handled,
	"job/settled":                            linefile.Handled,
	"session/title":                          linefile.Handled,
	"request/header":                         linefile.Handled,
	"job/registered":                         linefile.Ignored,
	"step/start":                             linefile.Ignored,
	"step/end":                               linefile.Ignored,
	"system/message":                         linefile.Ignored,
	"developer/message":                      linefile.Ignored,
	"agent/inbox/spliced":                    linefile.Ignored,
	"request/context":                        linefile.Ignored,
	"model/selection":                        linefile.Ignored,
	"assistant/attempt":                      linefile.Ignored,
	"session/title-llm-request":              linefile.Ignored,
	"session/end-seed":                       linefile.Ignored,
	"session-log-deepseek/delivery-accepted": linefile.Ignored,
	"permission/preset":                      linefile.Ignored,
	"sandbox/mode":                           linefile.Ignored,
	"approval/policy":                        linefile.Ignored,
	"agent-preset/selected":                  linefile.Ignored,
	"approval/asked":                         linefile.Ignored,
	"approval/decided":                       linefile.Ignored,
	"compaction/start":                       linefile.Ignored,
	"compaction/end":                         linefile.Ignored,
	"compaction/prune":                       linefile.Ignored,
	"feedback/message-put":                   linefile.Ignored,
	"feedback/message-delete":                linefile.Ignored,
	"feedback/record":                        linefile.Ignored,
	"goal/change":                            linefile.Ignored,
	"hook/invoked":                           linefile.Ignored,
	"hook/result":                            linefile.Ignored,
	"image/offload":                          linefile.Ignored,
	"llm/retry":                              linefile.Ignored,
	"llm/retry-started":                      linefile.Ignored,
	"plan/mode":                              linefile.Ignored,
	"schedule/change":                        linefile.Ignored,
	"subagent/catalog":                       linefile.Ignored,
	"subagent/model-selection-policy":        linefile.Ignored,
	"team/member":                            linefile.Ignored,
	"team/message/delivered":                 linefile.Ignored,
	"team/mode":                              linefile.Ignored,
	"tool-workflow/run-start":                linefile.Ignored,
	"tool-workflow/run-end":                  linefile.Ignored,
	"tool-workflow/agent-end":                linefile.Ignored,
	"web/deepseek-search-llm-request":        linefile.Ignored,
	"working-directory/change":               linefile.Ignored,
	"workspace-root/change":                  linefile.Ignored,
	"workspace/changes":                      linefile.Ignored,

	"action-cards/decision":     linefile.Gap,
	"command/run":               linefile.Gap,
	"command/done":              linefile.Gap,
	"compaction/summary":        linefile.Gap,
	"deliverables/presented":    linefile.Gap,
	"subagent/descriptor":       linefile.Gap,
	"team/message/queued":       linefile.Gap,
	"team/task":                 linefile.Gap,
	"todo/write":                linefile.Gap,
	"tool-workflow/agent-start": linefile.Gap,
	"tool/ptc-dispatch":         linefile.Gap,
	"tool/ptc-dispatch-start":   linefile.Gap,
}}

const userSource = "user"

var contextSources = []string{
	"agent-instructions", "cua-activity", "cua-held-inputs", "cua-inputs-released", "hooks-claude-code", "hooks-codex",
	"latest-reminder", "model-selection", "plan-mode", "plugin-reference", "repeat-tool-reminder", "runtime-context",
	"session-reference", "skill-catalog", "skill-invocation", "time-context", "timeline-priority", "tmux-context",
	"todo-reminder", "tool-goal", "tool-jobs", "user-approval", "working-directory",
}

var enums = map[string]linefile.Enums{
	"user/message": {
		"data.source.kind":  append([]string{userSource}, contextSources...),
		"data.content.type": {"text", "image"},
	},
	"assistant/message": {"data.message.content.type": {"text", "reasoning", "tool-call"}},
	"tool/result":       {"data.message.content.type": {"text", "image"}},
	"turn/end":          {"data.reason.kind": {"completed", "aborted", "blocked", "error", "max-tokens", "interrupted", "forked"}},
}

func appendedZstd(r io.Reader) (io.Reader, func(), error) {
	d, closeDec, err := linefile.Zstd(r)
	if err != nil {
		return nil, nil, err
	}
	return openTail{d}, closeDec, nil
}

type openTail struct{ r io.Reader }

func (t openTail) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.EOF
	}
	return n, err
}

func texts(parts []part) string {
	var out []string
	for _, p := range parts {
		if p.Type == "text" {
			out = append(out, p.Text)
		}
	}
	return strings.Join(out, "\n\n")
}
