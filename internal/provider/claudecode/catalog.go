package claudecode

import (
	"encoding/json"

	"asx/internal/model"
	"asx/internal/provider/linefile"
)

func recordKind(line []byte) (string, bool) {
	var r struct {
		Type       string `json:"type"`
		Attachment struct {
			Type string `json:"type"`
		} `json:"attachment"`
	}
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return "", false
	}
	if r.Type == "attachment" {
		return r.Type + "/" + r.Attachment.Type, true
	}
	return r.Type, true
}

var Catalog = linefile.Catalog{Kind: recordKind, Roles: map[string]linefile.Role{
	"user":                      linefile.Handled,
	"assistant":                 linefile.Handled,
	"system":                    linefile.Handled,
	"custom-title":              linefile.Handled,
	"attachment/queued_command": linefile.Handled,
	"attachment/*":              linefile.Ignored,
	"agent-name":                linefile.Ignored,
	"api-request":               linefile.Ignored,
	"api-request-blob":          linefile.Ignored,
	"api-request-shape":         linefile.Ignored,
	"atis-latch":                linefile.Ignored,
	"cost-state":                linefile.Ignored,
	"file-history-delta":        linefile.Ignored,
	"file-history-snapshot":     linefile.Ignored,
	"last-prompt":               linefile.Ignored,
	"mode":                      linefile.Ignored,
	"pr-link":                   linefile.Ignored,
	"queue-operation":           linefile.Ignored,
	"relocated":                 linefile.Ignored,
	"tools-used":                linefile.Ignored,
	"worktree-state":            linefile.Ignored,
}}

func (p *Provider) CatalogFor(model.SourceRef) (linefile.Catalog, linefile.Decoder, bool) {
	return Catalog, nil, true
}

func (p *Provider) Catalogs() []linefile.Catalog { return []linefile.Catalog{Catalog} }
