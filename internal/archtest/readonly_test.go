package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var readOnlyPackages = []string{"internal/provider", "internal/pathutil", "internal/fswatch", "internal/capture", "internal/export", "internal/readview", "internal/redact", "cmd/asx"}

var readOnlyExempt = []string{"internal/provider/providertest"}

var allowedOS = map[string]bool{
	"Open": true, "Stat": true, "Lstat": true, "ReadDir": true, "ReadFile": true, "Readlink": true,
	"ErrNotExist": true, "ErrPermission": true,
	"File": true, "FileInfo": true, "FileMode": true, "DirEntry": true, "PathError": true,
	"ModeDir": true, "ModeSymlink": true, "ModeType": true, "ModeIrregular": true,
}

var cliEntryOS = map[string]bool{"Getwd": true, "Args": true, "Exit": true, "Stdout": true, "Stderr": true, "Interrupt": true}

var forbiddenImports = map[string]bool{
	"os/exec": true, "syscall": true, "io/ioutil": true, "net": true, "net/http": true, "plugin": true,
	"golang.org/x/sys/unix": true, "golang.org/x/sys/windows": true, "database/sql": true, "modernc.org/sqlite": true,
}

var databaseImports = map[string][]string{
	"database/sql":       {"internal/provider/dbsource", "internal/provider/opencode", "internal/provider/antigravity"},
	"modernc.org/sqlite": {"internal/provider/dbsource"},
}

var watcherWindows = map[string]bool{
	"Handle": true, "UTF16PtrFromString": true, "CreateFile": true, "CloseHandle": true,
	"FILE_LIST_DIRECTORY": true, "FILE_SHARE_READ": true, "FILE_SHARE_WRITE": true, "FILE_SHARE_DELETE": true,
	"OPEN_EXISTING": true, "FILE_FLAG_BACKUP_SEMANTICS": true, "FILE_FLAG_OVERLAPPED": true,
	"CreateEvent": true, "SetEvent": true, "ResetEvent": true, "Overlapped": true,
	"FILE_NOTIFY_CHANGE_FILE_NAME": true, "FILE_NOTIFY_CHANGE_DIR_NAME": true, "FILE_NOTIFY_CHANGE_SIZE": true,
	"FILE_NOTIFY_CHANGE_LAST_WRITE": true, "FILE_NOTIFY_CHANGE_CREATION": true,
	"ReadDirectoryChanges": true, "ERROR_IO_PENDING": true, "WaitForMultipleObjects": true,
	"INFINITE": true, "WAIT_OBJECT_0": true, "CancelIoEx": true, "GetOverlappedResult": true,
	"ERROR_NOTIFY_ENUM_DIR": true,
}

var watcherUnix = map[string]bool{
	"InotifyInit1": true, "InotifyAddWatch": true, "SizeofInotifyEvent": true,
	"IN_CLOEXEC": true, "IN_NONBLOCK": true, "IN_CREATE": true, "IN_MODIFY": true, "IN_CLOSE_WRITE": true,
	"IN_MOVED_FROM": true, "IN_MOVED_TO": true, "IN_DELETE": true, "IN_DELETE_SELF": true, "IN_MOVE_SELF": true,
	"IN_ONLYDIR": true, "IN_ISDIR": true, "IN_IGNORED": true, "IN_Q_OVERFLOW": true,
	"ENOENT": true, "ENOTDIR": true, "ENOSPC": true,
}

var watcherSystem = map[string]struct {
	pkg     string
	allowed map[string]bool
	os      map[string]bool
}{
	"internal/fswatch/native_windows.go": {"golang.org/x/sys/windows", watcherWindows, nil},
	"internal/fswatch/inotify_linux.go":  {"golang.org/x/sys/unix", watcherUnix, map[string]bool{"NewFile": true}},
}

var forbiddenCalls = map[string]bool{
	"Chmod": true, "Chown": true, "Lchown": true, "Chtimes": true,
	"Remove": true, "RemoveAll": true, "Rename": true, "Symlink": true, "Link": true,
	"Mkdir": true, "MkdirAll": true, "MkdirTemp": true, "Create": true, "CreateTemp": true,
	"WriteFile": true, "OpenFile": true, "Setenv": true, "Unsetenv": true, "Clearenv": true,
}

func TestAgentDataIsReadOnly(t *testing.T) {
	root := repoRoot(t)
	var files []string
	err := walkRepo(root, func(rel string) bool { return slices.Contains(readOnlyExempt, rel) }, func(path, rel string) error {
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") && slices.ContainsFunc(readOnlyPackages, func(pkg string) bool { return strings.HasPrefix(rel, pkg+"/") }) {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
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

func TestOnlyDbsourceOpensDatabasesAndOnlyDatabaseProvidersQueryThem(t *testing.T) {
	src := "package p\nimport (\n\t\"database/sql\"\n\t_ \"modernc.org/sqlite\"\n\t\"os/exec\"\n)\nvar _ = sql.Open\nvar _ = exec.Command\n"
	if got := readOnlyViolations("internal/provider/codex/p.go", src); len(got) != 3 {
		t.Fatalf("file provider violations: %v", got)
	}
	if got := readOnlyViolations("internal/provider/opencode/p.go", src); len(got) != 2 || strings.Contains(strings.Join(got, "\n"), `"database/sql"`) {
		t.Fatalf("database provider violations: %v", got)
	}
	if got := readOnlyViolations("internal/provider/dbsource/p.go", src); len(got) != 1 || !strings.Contains(got[0], `"os/exec"`) {
		t.Fatalf("dbsource violations: %v", got)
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
	osName, systemName := "", ""
	system := watcherSystem[name]
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		if system.pkg != "" && p == system.pkg && im.Name == nil {
			systemName = path.Base(p)
			continue
		}
		if forbiddenImports[p] && !slices.Contains(databaseImports[p], path.Dir(name)) {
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
			if !allowedOS[sel.Sel.Name] && !entry && !system.os[sel.Sel.Name] {
				add(sel, "os."+sel.Sel.Name+" is not an allowed read-only operation")
			}
			return true
		}
		if x, ok := sel.X.(*ast.Ident); ok && systemName != "" && x.Name == systemName && x.Obj == nil {
			if !system.allowed[sel.Sel.Name] {
				add(sel, systemName+"."+sel.Sel.Name+" is not an allowed watcher operation")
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

func TestSystemOperationsStayScopedToTheirWatcher(t *testing.T) {
	for _, tc := range []struct{ watcher, src, denied string }{
		{"internal/fswatch/native_windows.go", "package p\nimport \"golang.org/x/sys/windows\"\nvar _ = windows.ReadDirectoryChanges\nvar _ = windows.WriteFile\n", "windows.WriteFile"},
		{"internal/fswatch/inotify_linux.go", "package p\nimport (\"os\"\n\"golang.org/x/sys/unix\")\nvar _ = unix.InotifyAddWatch\nvar _ = os.NewFile\nvar _ = unix.Rename\n", "unix.Rename"},
	} {
		for _, name := range []string{"internal/provider/codex/p.go", "internal/pathutil/path.go", "internal/fswatch/native_windows.go", "internal/fswatch/inotify_linux.go"} {
			got := readOnlyViolations(name, tc.src)
			if name == tc.watcher {
				if len(got) != 1 || !strings.Contains(got[0], tc.denied) {
					t.Fatalf("%s: %v", name, got)
				}
			} else if len(got) < 2 || !strings.Contains(got[0], "golang.org/x/sys/") {
				t.Fatalf("%s: %v", name, got)
			}
		}
	}
}

func TestCLIEntryPermissionsStayScoped(t *testing.T) {
	src := `package main
import "os"
func main(){ os.Exit(len(os.Args)); _ = os.Stdout; _ = os.Stderr; _ = os.Interrupt; os.Getwd(); os.WriteFile("x",nil,0600) }
`
	if got := readOnlyViolations("cmd/asx/main.go", src); len(got) != 1 || !strings.Contains(got[0], "os.WriteFile") {
		t.Fatalf("entry permissions: %v", got)
	}
	for _, path := range []string{"internal/provider/codex/main.go", "cmd/asx/output.go"} {
		if got := readOnlyViolations(path, src); len(got) != 7 {
			t.Fatalf("%s: permissions leaked: %v", path, got)
		}
	}
}
