package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const installPackage = "internal/install"

func TestOnlyProvidersDeclareSkillFoldersAndOnlyTheInstallPackageNamesThemOtherwise(t *testing.T) {
	root := repoRoot(t)
	checked := 0
	err := walkRepo(root, func(rel string) bool { return rel == installPackage || rel == "internal/archtest" }, func(p, rel string) error {
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		checked++
		for _, v := range installPathViolations(rel, string(src)) {
			t.Error(v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no files checked")
	}
}

func installPathViolations(name, src string) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		return []string{name + ": " + err.Error()}
	}
	tags := map[*ast.BasicLit]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if field, ok := n.(*ast.Field); ok && field.Tag != nil {
			tags[field.Tag] = true
		}
		return true
	})
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		if _, ok := n.(*ast.ImportSpec); ok {
			return false
		}
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING || tags[lit] {
			return true
		}
		value, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		for _, s := range strings.Split(filepath.ToSlash(value), "/") {
			if s == "bin" || s == "skills" && !strings.HasPrefix(name, "internal/provider/") {
				out = append(out, name+":"+strconv.Itoa(fset.Position(lit.Pos()).Line)+": names "+strconv.Quote(value)+"; only providers declare skill folders and only "+installPackage+" names skill or command folders")
				break
			}
		}
		return true
	})
	return out
}
