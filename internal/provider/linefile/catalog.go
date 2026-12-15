package linefile

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"asx/internal/model"
	"asx/internal/provider/assemble"
)

type Role int

const (
	Handled Role = iota + 1
	Ignored
	Gap
)

type Catalog struct {
	Kind    func(line []byte) (string, bool)
	Version Field
	Roles   map[string]Role
	Enums   map[string]Enums
}

type Field struct{ Kind, Path string }

type Enums map[string][]string

type Counted interface {
	Catalogs() []Catalog
	CountKinds(ctx context.Context, into *Census) error
}

type Cataloged interface {
	Counted
	CatalogFor(ref model.SourceRef) (Catalog, Decoder, bool)
}

func (c Catalog) Role(kind string) (Role, bool) {
	r, ok := c.Roles[kind]
	return r, ok
}

func ValueKind(kind, path, value string) string { return kind + "#" + path + "=" + value }

func MissingValue(kind, path string) string { return ValueKind(kind, path, "") }

func (c Catalog) Unknown(kind string, line []byte) []string {
	if _, known := c.Role(kind); !known {
		return []string{kind}
	}
	enums := c.Enums[kind]
	if len(enums) == 0 {
		return nil
	}
	paths := make([]pathTail, 0, len(enums))
	for path := range enums {
		paths = append(paths, pathTail{path, path})
	}
	var out []string
	eachValue(bytes.TrimSpace(line), paths, func(path, value string) {
		if !slices.Contains(enums[path], value) {
			out = append(out, ValueKind(kind, path, value))
		}
	})
	slices.Sort(out)
	return slices.Compact(out)
}

var printable = regexp.MustCompile(`\A[A-Za-z0-9_.-]{1,40}\z`)

const unprintable = "(unprintable)"

type pathTail struct{ path, tail string }

func eachValue(raw json.RawMessage, paths []pathTail, visit func(path, value string)) {
	if len(raw) == 0 || string(raw) == "null" {
		return
	}
	if raw[0] == '[' {
		var elements []json.RawMessage
		if json.Unmarshal(raw, &elements) != nil {
			return
		}
		for _, element := range elements {
			eachValue(element, paths, visit)
		}
		return
	}
	below := map[string][]pathTail{}
	for _, p := range paths {
		if p.tail == "" {
			visit(p.path, scalar(raw))
			continue
		}
		field, tail, _ := strings.Cut(p.tail, ".")
		below[field] = append(below[field], pathTail{p.path, tail})
	}
	var fields map[string]json.RawMessage
	if len(below) == 0 || raw[0] != '{' || json.Unmarshal(raw, &fields) != nil {
		return
	}
	for field, paths := range below {
		eachValue(fields[field], paths, visit)
	}
}

func scalar(raw json.RawMessage) string {
	value := string(raw)
	if raw[0] == '"' && json.Unmarshal(raw, &value) != nil || !printable.MatchString(value) {
		return unprintable
	}
	return value
}

func UnknownKey(kind string) string { return assemble.UnknownKey(kind) }
