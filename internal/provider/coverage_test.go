package provider

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"testing"
)

func TestFieldsListsEveryConstant(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "coverage.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	declared := map[Field]bool{}
	for _, decl := range f.Decls {
		g, ok := decl.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, spec := range g.Specs {
			v := spec.(*ast.ValueSpec)
			if id, ok := v.Type.(*ast.Ident); !ok || id.Name != "Field" {
				continue
			}
			for i, n := range v.Names {
				lit, ok := v.Values[i].(*ast.BasicLit)
				if !ok {
					t.Fatalf("%s: want a string literal", n.Name)
				}
				declared[Field(lit.Value[1:len(lit.Value)-1])] = true
			}
		}
	}
	if len(declared) == 0 {
		t.Fatal("found no Field constants; the test is reading the wrong file")
	}
	seen := map[Field]bool{}
	for _, f := range Fields {
		if seen[f] {
			t.Errorf("Fields repeats %q", f)
		}
		seen[f] = true
		if !declared[f] {
			t.Errorf("Fields has %q, which is not a declared constant", f)
		}
	}
	for f := range declared {
		if !slices.Contains(Fields, f) {
			t.Errorf("Fields misses %q", f)
		}
	}
}
