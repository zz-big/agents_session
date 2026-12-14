package providertest

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
	"asx/internal/store/storetest"
)

type catalogs struct {
	of  func(rel string) (linefile.Catalog, bool)
	all []linefile.Catalog
}

func catalogsOf(p provider.Provider, home string) (catalogs, bool) {
	c, ok := p.(linefile.Cataloged)
	if !ok || len(c.Catalogs()) == 0 {
		return catalogs{}, false
	}
	return catalogs{all: c.Catalogs(), of: func(rel string) (linefile.Catalog, bool) {
		catalog, _, ok := c.CatalogFor(model.SourceRef{Agent: p.Info().Agent, Path: filepath.Join(home, filepath.FromSlash(rel))})
		return catalog, ok
	}}, true
}

func (c catalogs) role(kind string) (linefile.Role, bool) {
	for _, catalog := range c.all {
		if role, ok := catalog.Role(kind); ok {
			return role, true
		}
	}
	return 0, false
}

func Catalog(t *testing.T, newProvider func(home string) provider.Provider, cases []FileCase, unknown []string) {
	t.Helper()
	home := t.TempDir()
	cats, ok := catalogsOf(newProvider(home), home)
	if !ok {
		t.Fatal("provider declares no record catalog")
	}
	var snaps []storetest.Snapshot
	for _, c := range cases {
		snaps = append(snaps, Parse(t, newProvider, c))
	}
	for _, problem := range catalogProblems(cases, snaps, cats, unknown) {
		t.Error(problem)
	}
	for _, problem := range ablationProblems(cases, snaps, cats, func(c FileCase) storetest.Snapshot { return Parse(t, newProvider, c) }) {
		t.Error(problem)
	}
}

func eachKind(c FileCase, cats catalogs, visit func(rel string, n int, kind string)) {
	rels := make([]string, 0, len(c.Files))
	for rel := range c.Files {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	for _, rel := range rels {
		catalog, ok := cats.of(rel)
		if !ok {
			continue
		}
		for n, line := range strings.Split(c.Files[rel], "\n") {
			if kind, ok := catalog.Kind([]byte(line)); ok {
				visit(rel, n, kind)
			}
		}
	}
}

type blanked struct {
	path string
	key  string
}

func blankKind(c FileCase, cats catalogs, kind string) (FileCase, map[blanked]bool) {
	out := FileCase{Name: c.Name, Files: map[string]string{}, Encode: c.Encode}
	gone := map[blanked]bool{}
	for rel, content := range c.Files {
		catalog, ok := cats.of(rel)
		if !ok {
			out.Files[rel] = content
			continue
		}
		var b strings.Builder
		offset := 0
		for _, line := range strings.SplitAfter(content, "\n") {
			body := strings.TrimSuffix(line, "\n")
			if k, ok := catalog.Kind([]byte(body)); ok && k == kind && len(body) >= 2 {
				gone[blanked{rel, strconv.Itoa(offset)}] = true
				line = "{}" + strings.Repeat(" ", len(body)-2) + line[len(body):]
			}
			b.WriteString(line)
			offset += len(line)
		}
		out.Files[rel] = b.String()
	}
	return out, gone
}

func withoutBlanked(s storetest.Snapshot, gone map[blanked]bool) storetest.Snapshot {
	var diags []model.Diagnostic
	for _, d := range s.Diagnostics {
		if d.Code == model.DiagnosticBadRecord && gone[blanked{d.Source.Path, d.Key}] {
			continue
		}
		diags = append(diags, d)
	}
	s.Diagnostics = diags
	return s
}

func ablationProblems(cases []FileCase, snaps []storetest.Snapshot, cats catalogs, parse func(FileCase) storetest.Snapshot) []string {
	present := map[string][]int{}
	for i, c := range cases {
		eachKind(c, cats, func(_ string, _ int, kind string) {
			if !slices.Contains(present[kind], i) {
				present[kind] = append(present[kind], i)
			}
		})
	}
	var out []string
	for kind, idx := range present {
		role, known := cats.role(kind)
		if !known {
			continue
		}
		var changed []string
		for _, i := range idx {
			ablated, gone := blankKind(cases[i], cats, kind)
			if !reflect.DeepEqual(withoutBlanked(parse(ablated), gone), snaps[i]) {
				changed = append(changed, cases[i].Name)
			}
		}
		switch {
		case role == linefile.Handled && len(changed) == 0:
			out = append(out, fmt.Sprintf("handled kind %q changes nothing in any fixture; mark it ignored or add a fixture where it matters", kind))
		case role == linefile.Ignored && len(changed) > 0:
			out = append(out, fmt.Sprintf("ignored kind %q changes the result in %s; mark it handled", kind, strings.Join(changed, ", ")))
		}
	}
	slices.Sort(out)
	return out
}

func catalogProblems(cases []FileCase, snaps []storetest.Snapshot, cats catalogs, unknown []string) []string {
	var out []string
	seen := map[string]bool{}
	reported := map[string]bool{}
	for i, c := range cases {
		eachKind(c, cats, func(rel string, n int, kind string) {
			seen[kind] = true
			if _, known := cats.role(kind); !known && !slices.Contains(unknown, kind) {
				out = append(out, fmt.Sprintf("%s: %s line %d has kind %q, which is not in the catalog", c.Name, rel, n+1, kind))
			}
		})
		for _, d := range snaps[i].Diagnostics {
			if d.Code == model.DiagnosticUnknownRecord {
				reported[d.Key] = true
			}
		}
	}
	for _, catalog := range cats.all {
		for kind, role := range catalog.Roles {
			wildcard := strings.HasSuffix(kind, "/"+linefile.Wildcard)
			switch {
			case wildcard && role != linefile.Ignored:
				out = append(out, fmt.Sprintf("wildcard %q must be ignored; list handled kinds one by one", kind))
			case !wildcard && role == linefile.Handled && !seen[kind]:
				out = append(out, fmt.Sprintf("handled kind %q appears in no fixture", kind))
			}
		}
	}
	for _, kind := range unknown {
		if _, known := cats.role(kind); known {
			out = append(out, fmt.Sprintf("unknown kind %q is in the catalog", kind))
		}
		if !seen[kind] || !reported[linefile.UnknownKey(kind)] {
			out = append(out, fmt.Sprintf("unknown kind %q needs a fixture that reports it as %s", kind, model.DiagnosticUnknownRecord))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
