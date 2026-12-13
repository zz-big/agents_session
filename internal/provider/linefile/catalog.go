package linefile

import (
	"fmt"
	"strings"

	"asx/internal/model"
)

type Role int

const (
	Handled Role = iota + 1
	Ignored
)

type Catalog struct {
	Kind  func(line []byte) (string, bool)
	Roles map[string]Role
}

type Cataloged interface {
	Catalogs() []Catalog
	CatalogFor(ref model.SourceRef) (Catalog, Decoder, bool)
}

const Wildcard = "*"

func (c Catalog) Role(kind string) (Role, bool) {
	if r, ok := c.Roles[kind]; ok {
		return r, true
	}
	i := strings.LastIndexByte(kind, '/')
	if i < 0 {
		return 0, false
	}
	r, ok := c.Roles[kind[:i+1]+Wildcard]
	return r, ok
}

func UnknownKey(kind string) string { return "kind:" + kind }

func (c Catalog) Report(kind string, b *model.Batch) {
	if _, known := c.Role(kind); known {
		return
	}
	b.Diagnostics = append(b.Diagnostics, model.Diagnostic{
		Key:     UnknownKey(kind),
		Code:    model.DiagnosticUnknownRecord,
		Message: fmt.Sprintf("record kind %q is not in the catalog", kind),
	})
}

func ReportUnknown(b *model.Batch, kind string) {
	key := UnknownKey(kind)
	for _, d := range b.Diagnostics {
		if d.Key == key {
			return
		}
	}
	b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: key, Code: model.DiagnosticUnknownRecord, Message: fmt.Sprintf("record kind %q is not handled", kind)})
}
