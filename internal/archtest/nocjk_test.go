package archtest

import (
	"bufio"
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
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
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
		rel, _ := filepath.Rel(root, path)
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for n := 1; sc.Scan(); n++ {
			if hasCJK(sc.Text()) {
				t.Errorf("%s:%d: CJK text in code", rel, n)
			}
		}
		return sc.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
}

func hasCJK(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return unicode.Is(unicode.Han, r) ||
			(r >= 0x3000 && r <= 0x303F) || // CJK symbols and punctuation
			(r >= 0xFF00 && r <= 0xFFEF) // full-width forms
	}) >= 0
}
