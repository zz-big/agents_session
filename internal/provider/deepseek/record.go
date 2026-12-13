package deepseek

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"asx/internal/model"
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
	Type string `json:"type"`
	Text string `json:"text"`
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

func decodeRecord(line []byte) (record, bool) {
	var r record
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return record{}, false
	}
	return r, true
}

func recordKind(line []byte) (string, bool) {
	r, ok := decodeRecord(line)
	return r.Type, ok
}

var Catalog = linefile.Catalog{Kind: recordKind, Roles: map[string]linefile.Role{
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
}}

var contextSources = map[string]bool{"agent-instructions": true, "runtime-context": true, "skill-catalog": true, "time-context": true}

func (p *Provider) CatalogFor(ref model.SourceRef) (linefile.Catalog, linefile.Decoder, bool) {
	_, ok := p.sessionID(ref)
	return Catalog, appendedZstd, ok
}

func (p *Provider) Catalogs() []linefile.Catalog { return []linefile.Catalog{Catalog} }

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

func millis(ms int64) *time.Time {
	if ms <= 0 {
		return nil
	}
	return new(time.UnixMilli(ms).UTC())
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
