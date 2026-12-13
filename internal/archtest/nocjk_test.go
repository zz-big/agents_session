package archtest

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
)

// codeExts are the file types treated as code. Docs (*.md) are excluded.
var codeExts = map[string]bool{
	".go": true, ".sql": true, ".html": true, ".css": true,
	".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".json": true,
	".mod": true, ".sh": true, ".yml": true, ".yaml": true, ".toml": true,
}

var codeNames = map[string]bool{"Makefile": true, "AGENTS.md": true, "CLAUDE.md": true}

// TestNoCJKInCode fails if any code file contains CJK characters, including
// full-width punctuation. User-facing text belongs in i18n resources.
func TestNoCJKInCode(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	violations, err := cjkViolations(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, violation := range violations {
		t.Error(violation)
	}
}

func cjkViolations(root string) ([]string, error) {
	var violations []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			// Only this root-relative directory is generated frontend code. Nested
			// dist directories and all hand-written frontend sources remain checked.
			if filepath.ToSlash(rel) == "frontend/dist" {
				return filepath.SkipDir
			}
			switch d.Name() {
			case ".git", ".idea", "node_modules", "build", "bin", "docs", "i18n":
				return filepath.SkipDir
			}
			return nil
		}
		if !codeExts[filepath.Ext(path)] && !codeNames[d.Name()] {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for n := 1; sc.Scan(); n++ {
			if hasCJK(sc.Text()) {
				violations = append(violations, fmt.Sprintf("%s:%d: CJK text in code", rel, n))
			}
		}
		return sc.Err()
	})
	return violations, err
}

func TestCJKGeneratedFrontendBoundary(t *testing.T) {
	root := t.TempDir()
	content := []byte("const value = '" + string(rune(0x4e2d)) + "';\n")
	paths := []string{
		"frontend/dist/assets/index.js", "frontend/src/labels.ts", "frontend/manual.html",
		"nested/frontend/dist/index.js", "frontend/nested/dist/index.js", "i18n/labels.json",
	}
	for _, rel := range paths {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := cjkViolations(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"frontend/manual.html:1: CJK text in code",
		"frontend/nested/dist/index.js:1: CJK text in code",
		"frontend/src/labels.ts:1: CJK text in code",
		"nested/frontend/dist/index.js:1: CJK text in code",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("violations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func hasCJK(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return unicode.Is(unicode.Han, r) ||
			(r >= 0x3000 && r <= 0x303F) || // CJK symbols and punctuation
			(r >= 0xFF00 && r <= 0xFFEF) // full-width forms
	}) >= 0
}
