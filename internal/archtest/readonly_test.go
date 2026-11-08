package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Agent data is read-only: the packages that touch agent files may read them
// and nothing else. They must not write, create, delete, rename or change
// permissions or times of any file, must not run programs (an agent's CLI
// could change its own state or configuration), and must not use the network.
// Files opened with os.Open are read-only at the OS level, so writes through
// an *os.File fail even where this check cannot see them.
//
// The check is an allowlist of os identifiers plus a list of forbidden
// imports and method names; a new need is added here deliberately.
var readOnlyPackages = []string{"internal/provider", "internal/fswatch", "internal/capture", "internal/export", "internal/readview", "internal/redact", "cmd/asx"}

// readOnlyExempt are harness packages under readOnlyPackages: they build
// fixture homes and are not linked into the app.
var readOnlyExempt = []string{"internal/provider/providertest"}

var allowedOS = map[string]bool{
	"Open": true, "Stat": true, "Lstat": true, "ReadDir": true, "ReadFile": true, "Readlink": true,
	"IsNotExist": true, "IsExist": true, "IsPermission": true, "ErrNotExist": true, "ErrPermission": true,
	"File": true, "FileInfo": true, "FileMode": true, "DirEntry": true, "PathError": true,
	"ModeDir": true, "ModeSymlink": true, "ModeType": true, "ModeIrregular": true,
}

// Only the CLI entry point can access its arguments, standard streams and
// process exit. Providers and command implementations retain the read-only
// OS allowlist; file writes, subprocesses and network imports stay forbidden.
var cliEntryOS = map[string]bool{"Getwd": true, "Args": true, "Exit": true, "Stdout": true, "Stderr": true}

var forbiddenImports = map[string]bool{
	"os/exec": true, "syscall": true, "io/ioutil": true, "net": true, "net/http": true, "plugin": true,
	"golang.org/x/sys/unix": true, "database/sql": true, "modernc.org/sqlite": true,
}

// forbiddenCalls are method or function names that change files, whatever
// the receiver (os.File, fs wrappers, third-party helpers). Truncate is not
// listed because time.Time has one; on a read-only *os.File it fails anyway.
// Chmod and Chown are, because they succeed on a read-only descriptor.
var forbiddenCalls = map[string]bool{
	"Chmod": true, "Chown": true, "Lchown": true, "Chtimes": true,
	"Remove": true, "RemoveAll": true, "Rename": true, "Symlink": true, "Link": true,
	"Mkdir": true, "MkdirAll": true, "MkdirTemp": true, "Create": true, "CreateTemp": true,
	"WriteFile": true, "OpenFile": true, "Setenv": true, "Unsetenv": true, "Clearenv": true,
}

func TestAgentDataIsReadOnly(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, dir := range readOnlyPackages {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			for _, ex := range readOnlyExempt {
				if d.IsDir() && rel == ex {
					return filepath.SkipDir
				}
			}
			if !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(files) == 0 {
		t.Fatal("no files checked")
	}
	for _, path := range files {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, path)
		for _, v := range readOnlyViolations(filepath.ToSlash(rel), string(src)) {
			t.Error(v)
		}
	}
}

// TestReadOnlyCheckerRejectsWrites proves the checker is not vacuous.
func TestReadOnlyCheckerRejectsWrites(t *testing.T) {
	src := `package p
import (
	"os"
	sys "os/exec"
)
func f(file *os.File) {
	os.WriteFile("x", nil, 0o644)
	_, _ = os.Open("x")
	_ = sys.Command("agent")
	file.Chmod(0o600)
	var b strings.Builder
	b.WriteString("fine")
}`
	got := readOnlyViolations("p.go", src)
	want := []string{
		`p.go:4: imports "os/exec"`,
		`p.go:7: os.WriteFile is not an allowed read-only operation`,
		`p.go:10: calls Chmod, which changes files`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("violations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func readOnlyViolations(name, src string) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		return []string{name + ": " + err.Error()}
	}
	type finding struct {
		pos token.Pos
		msg string
	}
	var found []finding
	add := func(n ast.Node, msg string) {
		found = append(found, finding{n.Pos(), name + ":" + strconv.Itoa(fset.Position(n.Pos()).Line) + ": " + msg})
	}
	osName := ""
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		if forbiddenImports[p] {
			add(im, "imports "+strconv.Quote(p))
		}
		if p == "os" {
			osName = "os"
			if im.Name != nil {
				osName = im.Name.Name
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); ok && osName != "" && x.Name == osName && x.Obj == nil {
			entry := name == "cmd/asx/main.go" && cliEntryOS[sel.Sel.Name]
			if !allowedOS[sel.Sel.Name] && !entry {
				add(sel, "os."+sel.Sel.Name+" is not an allowed read-only operation")
			}
			return true
		}
		if forbiddenCalls[sel.Sel.Name] {
			add(sel, "calls "+sel.Sel.Name+", which changes files")
		}
		return true
	})
	sort.Slice(found, func(i, j int) bool { return found[i].pos < found[j].pos })
	var out []string
	for _, f := range found {
		out = append(out, f.msg)
	}
	return out
}

func TestCLIEntryPermissionsStayScoped(t *testing.T) {
	src := `package main
import "os"
func main(){ os.Exit(len(os.Args)); _ = os.Stdout; _ = os.Stderr; os.Getwd(); os.WriteFile("x",nil,0600) }
`
	if got := readOnlyViolations("cmd/asx/main.go", src); len(got) != 1 || !strings.Contains(got[0], "os.WriteFile") {
		t.Fatalf("entry permissions: %v", got)
	}
	for _, path := range []string{"internal/provider/codex/main.go", "cmd/asx/output.go"} {
		if got := readOnlyViolations(path, src); len(got) != 6 {
			t.Fatalf("%s: permissions leaked: %v", path, got)
		}
	}
}
