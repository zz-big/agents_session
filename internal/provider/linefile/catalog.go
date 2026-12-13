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

func (c Catalog) Report(line []byte, b *model.Batch) {
	kind, ok := c.Kind(line)
	if !ok {
		return
	}
	if _, known := c.Role(kind); known {
		return
	}
	b.Diagnostics = append(b.Diagnostics, model.Diagnostic{
		Key:     UnknownKey(kind),
		Code:    model.DiagnosticUnknownRecord,
		Message: fmt.Sprintf("record kind %q is not in the catalog", kind),
	})
}
