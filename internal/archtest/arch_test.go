package archtest

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const module = "asx"

var rules = map[string][]string{
	"internal/model":               {},
	"internal/config":              {},
	"internal/atomicfile":          {},
	"internal/snapshot":            {},
	"internal/projects":            {"internal/model", "internal/provider", "internal/atomicfile"},
	"internal/fswatch":             {},
	"internal/provider":            {"internal/model"},
	"internal/repoid":              {},
	"internal/install":             {"internal/model", "internal/atomicfile"},
	"internal/textindex":           {},
	"internal/provider/*":          {"internal/model", "internal/provider", "internal/provider/linefile", "internal/provider/filesource", "internal/provider/assemble"},
	"internal/provider/assemble":   {"internal/model"},
	"internal/provider/linefile":   {"internal/model", "internal/provider", "internal/provider/assemble"},
	"internal/provider/filesource": {"internal/model", "internal/provider", "internal/provider/linefile", "internal/provider/assemble"},
	"internal/provider/all": {
		"internal/model", "internal/provider", "internal/provider/claudecode", "internal/provider/codex", "internal/provider/deepseek", "internal/provider/grokbuild", "internal/provider/kimi", "internal/provider/opencode", "internal/provider/linefile",
	},
	"internal/provider/providertest": {
		"internal/model", "internal/provider", "internal/testkit", "internal/store", "internal/store/storetest", "internal/provider/linefile",
	},
	"internal/store":           {"internal/model"},
	"internal/store/storetest": {"internal/model", "internal/store"},
	"internal/testkit":         {"internal/model", "internal/provider", "internal/provider/assemble", "internal/provider/filesource", "internal/provider/linefile", "internal/fswatch", "internal/store", "internal/store/sqlite"},
	"internal/store/sqlite":    {"internal/model", "internal/store", "internal/textindex"},
	"internal/capture":         {"internal/model", "internal/fswatch", "internal/provider", "internal/store", "internal/projects", "internal/repoid"},
	"internal/redact":          {},
	"internal/readview":        {"internal/model", "internal/store", "internal/readmodel", "internal/redact"},
	"internal/readmodel":       {"internal/model", "internal/store"},
	"internal/export":          {"internal/model", "internal/store", "internal/readmodel"},
	"internal/remote":          {"internal/model", "internal/store", "internal/atomicfile"},
	"internal/remote/tailnet":  {"internal/remote", "internal/store"},
	"internal/service":         {"internal/model", "internal/store", "internal/capture", "internal/export", "internal/readview", "internal/projects", "internal/install", "internal/remote"},
	"internal/app": {
		"internal/capture", "internal/config", "internal/fswatch", "internal/provider", "internal/provider/all", "internal/provider/linefile",
		"internal/service", "internal/store", "internal/store/sqlite", "internal/projects", "internal/model", "internal/snapshot", "internal/install", "skills",
		"internal/remote",
	},
	"internal/app/tailnethost": {"internal/app", "internal/remote", "internal/remote/tailnet", "internal/store"},
	"internal/archtest":        {},
	"cmd/asx":                  {"internal/app", "internal/config", "internal/service", "internal/store", "internal/model", "internal/export", "internal/readmodel", "internal/readview", "internal/redact", "internal/repoid", "internal/remote", "internal/app/tailnethost"},
	"cmd/asx-census":           {"internal/app", "internal/config"},
	"cmd/asx-app":              {"internal/app", "internal/app/tailnethost", "internal/atomicfile", "internal/config", "internal/service", "frontend"},
	"frontend":                 {},
	"skills":                   {},
}

var harness = []string{
	"internal/testkit", "internal/store/storetest", "internal/provider/providertest",
}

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

func TestCheckerRejectsViolations(t *testing.T) {
	prod := importGraph{}
	prod.add("internal/capture", "internal/store/sqlite")
	prod.add("internal/service", "internal/testkit")
	prod.add("internal/brandnew", "")
	test := importGraph{}
	test.add("internal/capture", "internal/testkit")
	test.add("internal/capture", "internal/store/storetest")
	test.add("internal/export", "internal/store/sqlite")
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
	root := repoRoot(t)
	prod, test = importGraph{}, importGraph{}
	fset := token.NewFileSet()
	err := walkRepo(root, nil, func(path, _ string) error {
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
