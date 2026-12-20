//go:build unix

package install

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeTestCommand(target, link string) error  { return os.Symlink(target, link) }
func readTestCommand(link string) (string, error) { return os.Readlink(link) }

func TestCommandLinkFollowsTheAppToANewFolderButNotAwayFromAnotherCopy(t *testing.T) {
	i, home := setup(t)
	oldCopy := filepath.Join(t.TempDir(), "asx.app/Contents/MacOS", testCommandName("asx"))
	link := func(target string) {
		t.Helper()
		if err := errors.Join(os.RemoveAll(i.CLIPath()), os.MkdirAll(filepath.Dir(i.CLIPath()), 0o755)); err != nil {
			t.Fatal(err)
		}
		if err := writeTestCommand(target, i.CLIPath()); err != nil {
			t.Fatal(err)
		}
	}
	link(oldCopy)
	if s, err := i.CLIState(); err != nil || s != Outdated {
		t.Fatalf("link to a moved app: %s, %v", s, err)
	}
	if err := i.InstallCLI(); err != nil {
		t.Fatal(err)
	}
	if s, err := i.CLIState(); err != nil || s != Installed {
		t.Fatalf("after relinking: %s, %v", s, err)
	}
	link(oldCopy)
	if err := i.RemoveCLI(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(i.CLIPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dead link left behind: %v", err)
	}
	write(t, oldCopy, "another copy")
	for _, target := range []string{oldCopy, filepath.Join(home, "missing/asx")} {
		link(target)
		if err := errors.Join(i.InstallCLI(), i.RemoveCLI()); err != nil {
			t.Fatal(err)
		}
		if got, err := readTestCommand(i.CLIPath()); err != nil || got != target {
			t.Fatalf("link to %s changed to %s: %v", target, got, err)
		}
	}
}
