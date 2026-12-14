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

var codeExts = map[string]bool{
	".go": true, ".sql": true, ".html": true, ".css": true,
	".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".json": true,
	".mod": true, ".sh": true, ".yml": true, ".yaml": true, ".toml": true,
}

var codeNames = map[string]bool{"Makefile": true, "AGENTS.md": true, "CLAUDE.md": true}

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
	err := walkRepo(root, func(rel string) bool { return rel == "frontend/dist" || rel == "docs" || rel == "i18n" }, func(path, rel string) error {
		if !codeExts[filepath.Ext(path)] && !codeNames[filepath.Base(path)] {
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

func hasCJK(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return unicode.Is(unicode.Han, r) ||
			(r >= 0x3000 && r <= 0x303F) ||
			(r >= 0xFF00 && r <= 0xFFEF)
	}) >= 0
}
