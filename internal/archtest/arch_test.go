// Package archtest owns the layering rules (production and test files) and
// the no-CJK-in-code rule. Every package must be registered in rules.
package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const module = "asx"

// rules maps a package to the in-module packages it may import. A key ending
// in "/*" matches its direct subpackages.
var rules = map[string][]string{
	"internal/model":      {},
	"internal/config":     {},
	"internal/projects":   {"internal/model", "internal/provider"},
	"internal/fswatch":    {},
	"internal/provider":   {"internal/model"},
	"internal/repoid":     {},
	"internal/textindex":  {},
	"internal/provider/*": {"internal/model", "internal/provider", "internal/provider/linefile"},
	// linefile is the shared resume mechanism of file-based providers.
	"internal/provider/linefile": {"internal/model"},
	"internal/provider/all": {
		"internal/provider", "internal/provider/claudecode", "internal/provider/codex", "internal/provider/opencode",
	},
	"internal/provider/providertest": {
		"internal/model", "internal/provider", "internal/memstore", "internal/store", "internal/store/storetest",
	},
	"internal/store":           {"internal/model"},
	"internal/store/storetest": {"internal/model", "internal/store"},
	"internal/memstore":        {"internal/model", "internal/store", "internal/textindex"},
	"internal/testkit":         {"internal/model", "internal/provider", "internal/fswatch", "internal/store"},
	"internal/store/sqlite":    {"internal/model", "internal/store", "internal/textindex"},
	"internal/capture":         {"internal/model", "internal/config", "internal/fswatch", "internal/provider", "internal/store", "internal/projects", "internal/repoid"},
	"internal/redact":          {},
	"internal/readview":        {"internal/model", "internal/store", "internal/export", "internal/redact"},
	"internal/export":          {"internal/model", "internal/store"},
	"internal/service":         {"internal/model", "internal/store", "internal/capture", "internal/export", "internal/projects"},
	"internal/app": {
		"internal/capture", "internal/config", "internal/fswatch", "internal/provider/all",
		"internal/service", "internal/store", "internal/store/sqlite", "internal/projects", "internal/model",
	},
	"internal/archtest": {},
	"cmd/asx":           {"internal/app", "internal/config", "internal/service", "internal/store", "internal/model", "internal/export", "internal/readview", "internal/redact"},
	"cmd/asx-dev":       {"internal/app", "internal/capture", "internal/config", "internal/store"},
	"cmd/asx-app":       {"internal/app", "internal/config", "internal/service", "frontend"},
	"frontend":          {},
}

// harness packages exist only for tests: test files may import them,
// production files may not (they appear in no production rule).
var harness = []string{
	"internal/memstore", "internal/testkit", "internal/store/storetest", "internal/provider/providertest",
}

// importGraph maps package -> in-module imports, for production and test files separately.
type importGraph map[string]map[string]bool

func (g importGraph) add(pkg, dep string) {
	if g[pkg] == nil {
		g[pkg] = map[string]bool{}
	}
	if dep != "" {
		g[pkg][dep] = true
	}
}

func TestLayering(t *testing.T) {
	prod, test := scan(t)
	for _, v := range violations(prod, test) {
		t.Error(v)
	}
}

// TestCheckerRejectsViolations proves the checker is not vacuous.
func TestCheckerRejectsViolations(t *testing.T) {
	prod := importGraph{}
	prod.add("internal/capture", "internal/store/sqlite") // concrete store in engine
	prod.add("internal/service", "internal/testkit")      // harness in production
	prod.add("internal/brandnew", "")                     // unregistered package
	test := importGraph{}
	test.add("internal/capture", "internal/testkit")     // allowed
	test.add("internal/capture", "internal/memstore")    // allowed
	test.add("internal/export", "internal/store/sqlite") // concrete store in a test
	got := violations(prod, test)
	want := []string{
		"internal/brandnew: not registered in layering rules",
		"internal/capture must not import internal/store/sqlite",
		"internal/service must not import internal/testkit",
		"internal/export (tests) must not import internal/store/sqlite",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("violations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// violations: production files follow rules; test files may additionally
// import their own package and the harness.
func violations(prod, test importGraph) []string {
	var out []string
	for _, pkg := range sortedKeys(prod) {
		allowed, ok := ruleFor(pkg)
		if !ok {
			out = append(out, pkg+": not registered in layering rules")
			continue
		}
		for _, dep := range sortedKeys(prod[pkg]) {
			if !contains(allowed, dep) {
				out = append(out, pkg+" must not import "+dep)
			}
		}
	}
	for _, pkg := range sortedKeys(test) {
		allowed, ok := ruleFor(pkg)
		if !ok {
			if _, inProd := prod[pkg]; !inProd {
				out = append(out, pkg+": not registered in layering rules")
			}
			continue
		}
		for _, dep := range sortedKeys(test[pkg]) {
			if dep != pkg && !contains(allowed, dep) && !contains(harness, dep) {
				out = append(out, pkg+" (tests) must not import "+dep)
			}
		}
	}
	return out
}

func scan(t *testing.T) (prod, test importGraph) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	prod, test = importGraph{}, importGraph{}
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "build", "bin":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		pkg := filepath.ToSlash(rel)
		g := prod
		if strings.HasSuffix(path, "_test.go") {
			g = test
		}
		g.add(pkg, "")
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			if strings.HasPrefix(p, module+"/") {
				g.add(pkg, strings.TrimPrefix(p, module+"/"))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return prod, test
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func ruleFor(pkg string) ([]string, bool) {
	if r, ok := rules[pkg]; ok {
		return r, true
	}
	if i := strings.LastIndex(pkg, "/"); i > 0 {
		if r, ok := rules[pkg[:i]+"/*"]; ok {
			return r, true
		}
	}
	return nil, false
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
