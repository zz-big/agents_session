package antigravity

import (
	"encoding/json"
	"regexp"
	"strings"

	"asx/internal/provider/linefile"
)

type record struct {
	Step    *int    `json:"step_index"`
	Type    string  `json:"type"`
	Status  string  `json:"status"`
	At      string  `json:"created_at"`
	Content string  `json:"content"`
	Error   string  `json:"error"`
	Media   []media `json:"media"`

	Model     string `json:"model"`
	Thinking  string `json:"thinking"`
	Input     *int64 `json:"input_tokens"`
	Output    *int64 `json:"output_tokens"`
	CacheRead *int64 `json:"cache_read_tokens"`
	Calls     []call `json:"tool_calls"`
}

type call struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type media struct {
	Mime string `json:"mime_type"`
	URI  string `json:"uri"`
}

func (transcripts) Decode(line []byte) (record, string, error) {
	var r record
	if json.Unmarshal(line, &r) != nil || r.Type == "" || r.Step == nil {
		return record{}, "", errRecord
	}
	return r, r.Type, nil
}

const (
	userInput       = "USER_INPUT"
	plannerResponse = "PLANNER_RESPONSE"
	toolOutput      = "GENERIC"
	compaction      = "CHECKPOINT"
	statusError     = "ERROR"
)

var Catalog = linefile.Catalog{Enums: enums, Roles: map[string]linefile.Role{
	userInput:       linefile.Handled,
	plannerResponse: linefile.Handled,
	toolOutput:      linefile.Handled,
	compaction:      linefile.Handled,

	"ERROR_MESSAGE": linefile.Ignored,

	"SYSTEM_MESSAGE": linefile.Gap,
}}

var enums = map[string]linefile.Enums{
	userInput:       {"source": {"USER_EXPLICIT"}},
	plannerResponse: {"status": {"DONE"}},
	toolOutput:      {"status": {"DONE", "RUNNING", statusError}},
}

const (
	requestOpen  = "<USER_REQUEST>\n"
	requestClose = "\n</USER_REQUEST>"
)

func typed(content string) string {
	body, ok := strings.CutPrefix(content, requestOpen)
	end := strings.LastIndex(body, requestClose)
	if !ok || end < 0 {
		return content
	}
	return body[:end]
}

var timing = regexp.MustCompile(`\A(?:(?:Created|Completed) At: \d{4}-\d{2}-\d{2}T\S+(?:\n|\z))+`)

func output(content string) string { return timing.ReplaceAllString(content, "") }
