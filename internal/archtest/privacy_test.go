package archtest

import (
	"bufio"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var privacyExts = map[string]bool{
	".go": true, ".c": true, ".h": true, ".sql": true, ".html": true, ".css": true,
	".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".json": true, ".jsonl": true,
	".mod": true, ".sh": true, ".yml": true, ".yaml": true, ".toml": true,
}

var (
	homePath = regexp.MustCompile(`(?:^|[\s"'=:(,\x60])(?:/Users|/home)/([A-Za-z0-9_.-]+)`)
	email    = regexp.MustCompile(`[A-Za-z0-9._%+-]+@([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+)(:?)`)
)

var placeholderUsers = map[string]bool{"me": true, "user": true, "example": true, "runner": true}

const privateTermsFile = ".git/info/asx-private-terms"

func TestNoPersonalDataInCode(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	terms := readTerms(t, filepath.Join(root, privateTermsFile))
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".idea", "node_modules", "build", "bin":
				return filepath.SkipDir
			}
			return nil
		}
		code := privacyExts[filepath.Ext(path)] || codeNames[d.Name()]
		doc := filepath.Ext(path) == ".md"
		if !code && !doc {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			if code {
				for _, m := range homePath.FindAllStringSubmatch(line, -1) {
					if !placeholderUsers[m[1]] {
						t.Errorf("%s:%d: real home path %q", rel, n, m[0])
					}
				}
				for _, ix := range email.FindAllStringSubmatchIndex(line, -1) {
					if ix[0] > 0 && strings.ContainsRune(":/", rune(line[ix[0]-1])) {
						continue
					}
					if ix[4] == ix[5] && !exampleDomain(line[ix[2]:ix[3]]) {
						t.Errorf("%s:%d: email address %q", rel, n, line[ix[0]:ix[1]])
					}
				}
			}
			lower := strings.ToLower(line)
			for _, term := range terms {
				if strings.Contains(lower, term) {
					t.Errorf("%s:%d: private term from %s", rel, n, privateTermsFile)
				}
			}
		}
		return sc.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
}

func exampleDomain(d string) bool {
	d = strings.ToLower(d)
	return d == "example.com" || d == "example.org" || d == "example.net" || strings.HasSuffix(d, ".example")
}

func readTerms(t *testing.T, path string) []string {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.ToLower(strings.TrimSpace(l)); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}
