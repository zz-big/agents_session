package providertest

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
	"asx/internal/store/storetest"
)

type CatalogCheck struct {
	Catalog linefile.Catalog
	Applies func(rel string) bool
	Unknown []string
}

func Catalog(t *testing.T, newProvider func(home string) provider.Provider, cases []FileCase, check CatalogCheck) {
	t.Helper()
	var snaps []storetest.Snapshot
	for _, c := range cases {
		snaps = append(snaps, Parse(t, newProvider, c))
	}
	for _, problem := range catalogProblems(cases, snaps, check) {
		t.Error(problem)
	}
}

func catalogProblems(cases []FileCase, snaps []storetest.Snapshot, check CatalogCheck) []string {
	var out []string
	seen := map[string]bool{}
	reported := map[string]bool{}
	for i, c := range cases {
		rels := make([]string, 0, len(c.Files))
		for rel := range c.Files {
			rels = append(rels, rel)
		}
		sort.Strings(rels)
		for _, rel := range rels {
			if !check.Applies(rel) {
				continue
			}
			for n, line := range strings.Split(c.Files[rel], "\n") {
				kind, ok := check.Catalog.Kind([]byte(line))
				if !ok {
					continue
				}
				seen[kind] = true
				if _, known := check.Catalog.Role(kind); !known && !slices.Contains(check.Unknown, kind) {
					out = append(out, fmt.Sprintf("%s: %s line %d has kind %q, which is not in the catalog", c.Name, rel, n+1, kind))
				}
			}
		}
		for _, d := range snaps[i].Diagnostics {
			if d.Code == model.DiagnosticUnknownRecord {
				reported[d.Key] = true
			}
		}
	}
	for kind, role := range check.Catalog.Roles {
		wildcard := strings.HasSuffix(kind, "/"+linefile.Wildcard)
		switch {
		case wildcard && role != linefile.Ignored:
			out = append(out, fmt.Sprintf("wildcard %q must be ignored; list handled kinds one by one", kind))
		case !wildcard && role == linefile.Handled && !seen[kind]:
			out = append(out, fmt.Sprintf("handled kind %q appears in no fixture", kind))
		}
	}
	for _, kind := range check.Unknown {
		if _, known := check.Catalog.Role(kind); known {
			out = append(out, fmt.Sprintf("unknown kind %q is in the catalog", kind))
		}
		if !seen[kind] || !reported[linefile.UnknownKey(kind)] {
			out = append(out, fmt.Sprintf("unknown kind %q needs a fixture that reports it as %s", kind, model.DiagnosticUnknownRecord))
		}
	}
	slices.Sort(out)
	return out
}
