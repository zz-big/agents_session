package archtest

import (
	"os"
	"path/filepath"
	"testing"
)

var ignoredDirs = map[string]bool{".git": true, ".idea": true, "node_modules": true, "build": true, "bin": true}

func repoRoot(t testing.TB) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func walkRepo(root string, skipDir func(rel string) bool, visit func(path, rel string) error) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && (ignoredDirs[d.Name()] || skipDir != nil && skipDir(rel)) {
				return filepath.SkipDir
			}
			return nil
		}
		return visit(path, rel)
	})
}
