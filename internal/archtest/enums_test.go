package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type sharedEnum struct {
	goPackage, goName string
	tsFile, tsName    string
}

var sharedEnums = []sharedEnum{
	{"internal/model", "ItemKind", "domain/history.ts", "itemKinds"},
	{"internal/model", "AttachmentKind", "domain/history.ts", "attachmentKinds"},
	{"internal/store", "DefaultSearchFields", "domain/search.ts", "searchFields"},
	{"internal/remote", "HostState", "domain/remote.ts", "remoteStates"},
	{"internal/remote", "DeviceStatus", "domain/remote.ts", "deviceStatuses"},
	{"internal/service", "MachineProblem", "domain/remote.ts", "machineProblems"},
	{"internal/install", "State", "domain/integration.ts", "integrationStates"},
}

func TestFrontendEnumsListTheGoValues(t *testing.T) {
	root := repoRoot(t)
	ts := frontendSources(t, map[string]bool{".ts": true})
	for _, e := range sharedEnums {
		goValues, err := goEnumValues(filepath.Join(root, e.goPackage), e.goName)
		if err != nil {
			t.Error(err)
			continue
		}
		tsValues, err := tsEnumValues(ts[e.tsFile], e.tsName)
		if err != nil {
			t.Errorf("%s: %v", e.tsFile, err)
			continue
		}
		if msg := enumMismatch(goValues, tsValues); msg != "" {
			t.Errorf("%s.%s and %s %s: %s", e.goPackage, e.goName, e.tsFile, e.tsName, msg)
		}
	}
}

func TestEnumCheckerReadsBothSidesAndRejectsDifferences(t *testing.T) {
	dir := t.TempDir()
	src := `package p

type Kind string

const (
	KindA Kind = "a"
	KindB Kind = "b"
	other      = "x"
)

var Defaults = []Kind{KindB}
`
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	kinds, err := goEnumValues(dir, "Kind")
	if err != nil || !slices.Equal(kinds, []string{"a", "b"}) {
		t.Fatalf("type values %v %v", kinds, err)
	}
	defaults, err := goEnumValues(dir, "Defaults")
	if err != nil || !slices.Equal(defaults, []string{"b"}) {
		t.Fatalf("var values %v %v", defaults, err)
	}
	if _, err := goEnumValues(dir, "Missing"); err == nil {
		t.Fatal("a missing Go name was accepted")
	}
	ts, err := tsEnumValues("export const kinds = [\n  'b', 'a',\n] as const;", "kinds")
	if err != nil || !slices.Equal(ts, []string{"b", "a"}) {
		t.Fatalf("ts values %v %v", ts, err)
	}
	if _, err := tsEnumValues("export const other = ['a'] as const;", "kinds"); err == nil {
		t.Fatal("a missing TypeScript list was accepted")
	}
	if msg := enumMismatch(kinds, ts); msg != "" {
		t.Fatalf("same values in another order: %s", msg)
	}
	if msg := enumMismatch(kinds, []string{"a", "c"}); msg != `only in Go: "b"; only in TypeScript: "c"` {
		t.Fatalf("mismatch: %s", msg)
	}
}

func goEnumValues(dir, name string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []*ast.File
	fset := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, entry.Name()), nil, 0)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	consts := map[string]string{}
	typed := map[string][]string{}
	var list []string
	found := false
	for _, f := range files {
		for _, decl := range f.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				v, ok := spec.(*ast.ValueSpec)
				if !ok {
					if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name.Name == name {
						found = true
					}
					continue
				}
				for i, n := range v.Names {
					if i >= len(v.Values) {
						continue
					}
					if gen.Tok == token.CONST {
						lit, ok := v.Values[i].(*ast.BasicLit)
						if !ok || lit.Kind != token.STRING {
							continue
						}
						s, err := strconv.Unquote(lit.Value)
						if err != nil {
							return nil, err
						}
						consts[n.Name] = s
						if id, ok := v.Type.(*ast.Ident); ok {
							typed[id.Name] = append(typed[id.Name], s)
						}
					}
					if gen.Tok == token.VAR && n.Name == name {
						found = true
						composite, ok := v.Values[i].(*ast.CompositeLit)
						if !ok {
							return nil, fmt.Errorf("%s.%s is not a slice literal", dir, name)
						}
						for _, el := range composite.Elts {
							id, ok := el.(*ast.Ident)
							if !ok {
								return nil, fmt.Errorf("%s.%s lists something other than constants", dir, name)
							}
							list = append(list, id.Name)
						}
					}
				}
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("%s declares no type or variable %s", dir, name)
	}
	if list == nil {
		return typed[name], nil
	}
	values := make([]string, len(list))
	for i, id := range list {
		v, ok := consts[id]
		if !ok {
			return nil, fmt.Errorf("%s.%s lists %s, which is not a string constant of the package", dir, name, id)
		}
		values[i] = v
	}
	return values, nil
}

var tsQuoted = regexp.MustCompile(`'([^']*)'`)

func tsEnumValues(src, name string) ([]string, error) {
	decl := regexp.MustCompile(`export const ` + regexp.QuoteMeta(name) + `\s*=\s*\[([^\]]*)\]\s*as const`).FindStringSubmatch(src)
	if decl == nil {
		return nil, fmt.Errorf("no export const %s = [...] as const", name)
	}
	var values []string
	for _, m := range tsQuoted.FindAllStringSubmatch(decl[1], -1) {
		values = append(values, m[1])
	}
	return values, nil
}

func enumMismatch(goValues, tsValues []string) string {
	var parts []string
	if only := missingFrom(goValues, tsValues); only != "" {
		parts = append(parts, "only in Go: "+only)
	}
	if only := missingFrom(tsValues, goValues); only != "" {
		parts = append(parts, "only in TypeScript: "+only)
	}
	return strings.Join(parts, "; ")
}

func missingFrom(have, other []string) string {
	var out []string
	for _, v := range have {
		if !slices.Contains(other, v) {
			out = append(out, strconv.Quote(v))
		}
	}
	return strings.Join(out, ", ")
}
