package opencode

import (
	"context"
	"database/sql"

	"asx/internal/provider/linefile"
)

const (
	messageKind = "message/"
	partKind    = "part/"
)

var Catalog = linefile.Catalog{Enums: enums, Roles: map[string]linefile.Role{
	messageKind + "user":      linefile.Handled,
	messageKind + "assistant": linefile.Handled,
	messageKind + "idle":      linefile.Handled,
	partKind + "text":         linefile.Handled,
	partKind + "reasoning":    linefile.Handled,
	partKind + "tool":         linefile.Handled,

	messageKind + "system":            linefile.Ignored,
	messageKind + "synthetic":         linefile.Ignored,
	messageKind + "skill":             linefile.Ignored,
	messageKind + "agent-switched":    linefile.Ignored,
	messageKind + "model-switched":    linefile.Ignored,
	messageKind + "location-switched": linefile.Ignored,

	messageKind + "shell":      linefile.Gap,
	messageKind + "compaction": linefile.Gap,
}}

var enums = map[string]linefile.Enums{
	messageKind + "assistant": {"content.type": {"text"}},
	messageKind + "idle":      {"outcome": {"succeeded", "failed", "interrupted"}},
	partKind + "tool": {
		"state.status":       {"streaming", "running", "completed", "error"},
		"state.content.type": {"text"},
	},
}

var _ linefile.Counted = (*Provider)(nil)

func (*Provider) Catalogs() []linefile.Catalog { return []linefile.Catalog{Catalog} }

func (p *Provider) CountKinds(ctx context.Context, into *linefile.Census) error {
	inv, err := p.Inventory(ctx)
	if err != nil {
		return err
	}
	return p.db.Query(ctx, func(db *sql.DB) error {
		for _, u := range inv.Units {
			r, err := readRecord(ctx, db, u.Ref.Unit)
			if err != nil {
				return err
			}
			into.Sources++
			into.Versions[r.session.version]++
			for _, m := range r.messages {
				Catalog.Tally(messageKind+m.kind, []byte(m.data), into)
			}
			for _, part := range r.parts {
				Catalog.Tally(partKind+part.kind, []byte(part.data), into)
			}
		}
		return nil
	})
}
