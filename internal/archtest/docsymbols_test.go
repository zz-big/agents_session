package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var symbolReference = regexp.MustCompile("`([a-z][a-z0-9]*)\\.([A-Z][A-Za-z0-9_]*)(?:\\.([A-Z][A-Za-z0-9_]*))?(?:\\(\\))?`")

type goSymbols map[string]map[string]bool

func (s goSymbols) add(pkg, name string) {
	if s[pkg] == nil {
		s[pkg] = map[string]bool{}
	}
	s[pkg][name] = true
}

func projectSymbols(root string) (goSymbols, error) {
	out := goSymbols{}
	fset := token.NewFileSet()
	err := walkRepo(root, nil, func(path, rel string) error {
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if !strings.HasPrefix(rel, "internal/") && !strings.HasPrefix(rel, "cmd/") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		pkg := f.Name.Name
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					out.add(pkg, d.Name.Name)
					continue
				}
				if recv := receiverName(d.Recv.List[0].Type); recv != "" {
					out.add(pkg, recv+"."+d.Name.Name)
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						out.add(pkg, s.Name.Name)
						fieldsOf(out, pkg, s)
					case *ast.ValueSpec:
						for _, n := range s.Names {
							out.add(pkg, n.Name)
						}
					}
				}
			}
		}
		return nil
	})
	return out, err
}

func fieldsOf(out goSymbols, pkg string, s *ast.TypeSpec) {
	var fields *ast.FieldList
	switch t := s.Type.(type) {
	case *ast.StructType:
		fields = t.Fields
	case *ast.InterfaceType:
		fields = t.Methods
	default:
		return
	}
	for _, f := range fields.List {
		for _, n := range f.Names {
			out.add(pkg, s.Name.Name+"."+n.Name)
		}
		if len(f.Names) == 0 {
			if name := receiverName(f.Type); name != "" {
				out.add(pkg, s.Name.Name+"."+name)
			}
		}
	}
}

func receiverName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return receiverName(t.X)
	case *ast.IndexExpr:
		return receiverName(t.X)
	case *ast.IndexListExpr:
		return receiverName(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name
	case *ast.Ident:
		return t.Name
	}
	return ""
}

func symbolViolations(name, src string, symbols goSymbols) []string {
	var out []string
	text := fencedBlock.ReplaceAllStringFunc(src, func(s string) string { return strings.Repeat("\n", strings.Count(s, "\n")) })
	for _, m := range symbolReference.FindAllStringSubmatchIndex(text, -1) {
		pkg, symbol := text[m[2]:m[3]], text[m[4]:m[5]]
		known, ok := symbols[pkg]
		if !ok {
			continue
		}
		ref := symbol
		if m[6] >= 0 {
			ref += "." + text[m[6]:m[7]]
		}
		if !known[ref] {
			out = append(out, name+":"+strconv.Itoa(1+strings.Count(src[:m[0]], "\n"))+": unknown symbol "+pkg+"."+ref)
		}
	}
	return out
}

func TestDocSymbolsExistInCode(t *testing.T) {
	root := repoRoot(t)
	symbols, err := projectSymbols(root)
	if err != nil {
		t.Fatal(err)
	}
	docs, err := markdownFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range docs {
		src, err := os.ReadFile(doc)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, doc)
		for _, v := range symbolViolations(rel, string(src), symbols) {
			t.Error(v)
		}
	}
}

func TestDocSymbolCheckerRejectsMissingSymbols(t *testing.T) {
	symbols := goSymbols{}
	symbols.add("store", "Reader")
	symbols.add("store", "Reader.Search")
	src := "`store.Reader` `store.Reader.Search()` `store.Gone` `store.Reader.Gone` `errors.Is` `Desktop.Search`\n```\n`store.Fenced`\n```\n"
	got := symbolViolations("d.md", src, symbols)
	want := []string{"d.md:1: unknown symbol store.Gone", "d.md:1: unknown symbol store.Reader.Gone"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("violations:\n%s", strings.Join(got, "\n"))
	}
}
