package model

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"testing"
)

// ItemKinds is maintained by hand; this test reads every ItemKind constant
// declared in the package and fails if the list misses or repeats one.
func TestItemKindsListsEveryConstant(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "model.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	declared := map[ItemKind]bool{}
	for _, decl := range f.Decls {
		g, ok := decl.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, spec := range g.Specs {
			v := spec.(*ast.ValueSpec)
			if id, ok := v.Type.(*ast.Ident); !ok || id.Name != "ItemKind" {
				continue
			}
			for i, n := range v.Names {
				lit, ok := v.Values[i].(*ast.BasicLit)
				if !ok {
					t.Fatalf("%s: want a string literal", n.Name)
				}
				declared[ItemKind(lit.Value[1:len(lit.Value)-1])] = true
			}
		}
	}
	if len(declared) == 0 {
		t.Fatal("found no ItemKind constants; the test is reading the wrong file")
	}
	seen := map[ItemKind]bool{}
	for _, k := range ItemKinds {
		if seen[k] {
			t.Errorf("ItemKinds repeats %q", k)
		}
		seen[k] = true
		if !declared[k] {
			t.Errorf("ItemKinds has %q, which is not a declared constant", k)
		}
	}
	for k := range declared {
		if !slices.Contains(ItemKinds, k) {
			t.Errorf("ItemKinds misses %q", k)
		}
	}
}
