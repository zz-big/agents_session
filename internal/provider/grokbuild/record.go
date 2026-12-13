package grokbuild

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider/linefile"
)

type record struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Role    string `json:"role"`
	Message *struct {
		Content []block `json:"content"`
	} `json:"message"`
}

type block struct {
	Type  string          `json:"type"`
	Text  string          `json:"text"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

func decodeRecord(line []byte) (record, string, bool) {
	var r record
	if json.Unmarshal(line, &r) != nil {
		return record{}, "", false
	}
	if r.Type != "" {
		return r, r.Type, true
	}
	if r.Role != "" && r.Message != nil {
		return r, r.Role, true
	}
	return record{}, "", false
}

func recordKind(line []byte) (string, bool) {
	_, kind, ok := decodeRecord(line)
	return kind, ok
}

var Catalog = linefile.Catalog{Kind: recordKind, Roles: map[string]linefile.Role{
	"user":       linefile.Handled,
	"assistant":  linefile.Handled,
	"turn_ended": linefile.Handled,
}}

func (p *Provider) CatalogFor(model.SourceRef) (linefile.Catalog, linefile.Decoder, bool) {
	return Catalog, nil, true
}

func (p *Provider) Catalogs() []linefile.Catalog { return []linefile.Catalog{Catalog} }

var (
	queryTag     = regexp.MustCompile(`(?s)<user_query>\s*(.*?)\s*</user_query>`)
	timestampTag = regexp.MustCompile(`(?s)<timestamp>\s*(.*?)\s*</timestamp>`)
	zoneSuffix   = regexp.MustCompile(`^(.*\S)\s*\(UTC(?:([+-])(\d{1,2})(?::(\d{2}))?)?\)$`)
)

type input struct {
	text    string
	at      *time.Time
	context bool
}

func userInput(blocks []block) input {
	var parts []string
	var in input
	tagged := true
	for _, b := range blocks {
		if b.Type != "text" {
			continue
		}
		if in.at == nil {
			if m := timestampTag.FindStringSubmatch(b.Text); m != nil {
				in.at = localTime(m[1])
			}
		}
		if m := queryTag.FindStringSubmatch(b.Text); m != nil {
			parts = append(parts, m[1])
			tagged = false
			continue
		}
		if !onlyTags(b.Text) {
			tagged = false
		}
		if text := strings.TrimSpace(timestampTag.ReplaceAllString(b.Text, "")); text != "" {
			parts = append(parts, text)
		}
	}
	in.text = strings.Join(parts, "\n\n")
	in.context = tagged
	return in
}

var outerTag = regexp.MustCompile(`^<([a-z_]+)>`)

func onlyTags(text string) bool {
	rest := strings.TrimSpace(text)
	for rest != "" {
		m := outerTag.FindStringSubmatch(rest)
		if m == nil {
			return false
		}
		end := strings.Index(rest, "</"+m[1]+">")
		if end < 0 {
			return false
		}
		rest = strings.TrimSpace(rest[end+len(m[1])+3:])
	}
	return true
}

func localTime(s string) *time.Time {
	m := zoneSuffix.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return nil
	}
	offset := 0
	if m[2] != "" {
		hours, _ := strconv.Atoi(m[3])
		minutes := 0
		if m[4] != "" {
			minutes, _ = strconv.Atoi(m[4])
		}
		if hours > 14 || minutes > 59 {
			return nil
		}
		offset = hours*3600 + minutes*60
		if m[2] == "-" {
			offset = -offset
		}
	}
	t, err := time.ParseInLocation("Monday, Jan 2, 2006, 3:04 PM", m[1], time.FixedZone("", offset))
	if err != nil {
		return nil
	}
	t = t.UTC()
	return &t
}
