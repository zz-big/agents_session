package linefile

import (
	"strings"

	"asx/internal/model"
	"asx/internal/provider/assemble"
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

func UnknownKey(kind string) string { return assemble.UnknownKey(kind) }
