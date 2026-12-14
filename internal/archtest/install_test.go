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
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == installPackage || rel == "internal/archtest" || strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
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

func TestInstallPathCheckerRejectsSkillAndCommandFolders(t *testing.T) {
	src := "package p\nimport \"path/filepath\"\nvar a = filepath.Join(\".claude\", \"skills\")\nvar b = \"/Users/me/.agents/skills/asx\"\nvar c = filepath.Join(\".local\", \"bin\")\nvar d = filepath.Join(\".local\", \"share\")\ntype T struct{ S []string `json:\"skills\"` }\n"
	got := installPathViolations("p.go", src)
	const rule = "; only providers declare skill folders and only internal/install names skill or command folders"
	want := []string{
		`p.go:3: names "skills"` + rule,
		`p.go:4: names "/Users/me/.agents/skills/asx"` + rule,
		`p.go:5: names "bin"` + rule,
	}
	if declared := installPathViolations("internal/provider/codex/p.go", src); len(declared) != 1 || !strings.Contains(declared[0], `"bin"`) {
		t.Fatalf("provider violations: %v", declared)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("violations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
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
