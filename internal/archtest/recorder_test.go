package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var modelRows = []string{"Batch", "Session", "Turn", "Item", "Call", "Result", "Usage", "SessionTitle", "Attachment", "Diagnostic"}

func rowsOutsideRecorder(fset *token.FileSet, file *ast.File) []string {
	var problems []string
	ast.Inspect(file, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.SelectorExpr:
			if pkg, ok := v.X.(*ast.Ident); ok && pkg.Name == "model" && v.Sel.Name == "Batch" {
				problems = append(problems, fmt.Sprintf("%s: names model.Batch", fset.Position(v.Pos())))
			}
		case *ast.CompositeLit:
			sel, ok := v.Type.(*ast.SelectorExpr)
			if !ok || len(v.Elts) == 0 {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "model" && slices.Contains(modelRows, sel.Sel.Name) {
				problems = append(problems, fmt.Sprintf("%s: builds a model.%s", fset.Position(v.Pos()), sel.Sel.Name))
			}
		}
		return true
	})
	return problems
}

func TestProvidersBuildModelRowsOnlyThroughTheRecorder(t *testing.T) {
	root, err := filepath.Abs("../../internal/provider")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() || sharedProviderPackage(e.Name()) {
			continue
		}
		files, err := filepath.Glob(filepath.Join(root, e.Name(), "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		var problems []string
		fset := token.NewFileSet()
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(fset, f, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			problems = append(problems, rowsOutsideRecorder(fset, file)...)
		}
		for _, p := range problems {
			t.Error(p)
		}
	}
}
