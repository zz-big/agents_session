package install

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"asx/internal/model"
)

var roots = map[model.Agent]string{"claudecode": ".claude/skills", "codex": ".agents/skills", "kimi": ".agents/skills", "toy": ""}

var skill = []byte("---\nname: asx\ndescription: fake skill\n---\nbody\n")

func setup(t *testing.T) (*Installer, string) {
	t.Helper()
	home := t.TempDir()
	cli := filepath.Join(t.TempDir(), testCommandName("asx"))
	if err := os.WriteFile(cli, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	return New("asx", home, skill, cli, roots), home
}

func testCommandName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func state(t *testing.T, i *Installer, agent string) State {
	t.Helper()
	s, err := i.SkillState(modelAgent(agent))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSkillInstallsIntoEachAgentFolderAndRemovesCleanly(t *testing.T) {
	i, home := setup(t)
	for agent, rel := range map[string]string{"claudecode": ".claude/skills/asx", "codex": ".agents/skills/asx"} {
		if got := state(t, i, agent); got != Absent {
			t.Fatalf("%s before install: %s", agent, got)
		}
		if err := i.InstallSkill(modelAgent(agent)); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(home, rel, "SKILL.md"))
		if err != nil || string(data) != string(skill) {
			t.Fatalf("%s skill: %q, %v", agent, data, err)
		}
		if got := state(t, i, agent); got != Installed {
			t.Fatalf("%s after install: %s", agent, got)
		}
		if err := i.RemoveSkill(modelAgent(agent)); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(home, rel)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s folder left behind: %v", agent, err)
		}
		if _, err := os.Stat(filepath.Dir(filepath.Join(home, rel))); err != nil {
			t.Fatalf("%s skills root removed: %v", agent, err)
		}
	}
}

func TestABuildWithAnotherNameLeavesTheInstalledSkillAndCommandAlone(t *testing.T) {
	i, home := setup(t)
	if err := errors.Join(i.InstallSkill("codex"), i.InstallCLI()); err != nil {
		t.Fatal(err)
	}
	devSkill := []byte("---\nname: asx-dev\ndescription: fake dev skill\n---\nbody\n")
	dev := New("asx-dev", home, devSkill, i.cli, roots)
	if got := state(t, dev, "codex"); got != Absent {
		t.Fatalf("dev sees the installed skill as %s", got)
	}
	if err := errors.Join(dev.InstallSkill("codex"), dev.InstallCLI()); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(home, ".agents/skills/asx-dev/SKILL.md")); err != nil || string(data) != string(devSkill) {
		t.Fatalf("dev skill: %q, %v", data, err)
	}
	if _, err := os.Lstat(dev.CLIPath()); err != nil {
		t.Fatal(err)
	}
	if err := dev.RemoveSkill("codex"); err != nil {
		t.Fatal(err)
	}
	if got := state(t, i, "codex"); got != Installed {
		t.Fatalf("installed skill after the dev build came and went: %s", got)
	}
	if s, err := i.CLIState(); err != nil || s != Installed {
		t.Fatalf("installed command: %s, %v", s, err)
	}
}

func TestSkillFolderAsxDidNotWriteIsLeftAlone(t *testing.T) {
	cases := map[string]func(home string){
		"other skill named asx": func(home string) {
			write(t, filepath.Join(home, ".claude/skills/asx/SKILL.md"), "---\nname: mine\n---\n")
		},
		"extra files": func(home string) {
			write(t, filepath.Join(home, ".claude/skills/asx/SKILL.md"), string(skill))
			write(t, filepath.Join(home, ".claude/skills/asx/notes.md"), "mine")
		},
		"plain file": func(home string) { write(t, filepath.Join(home, ".claude/skills/asx"), "mine") },
		"link elsewhere": func(home string) {
			write(t, filepath.Join(home, "elsewhere/SKILL.md"), string(skill))
			target, link := filepath.Join(home, "elsewhere"), filepath.Join(home, ".claude/skills/asx")
			var err error
			if runtime.GOOS == "windows" {
				_, err = exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
			} else {
				err = os.Symlink(target, link)
			}
			if err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			i, home := setup(t)
			if err := os.MkdirAll(filepath.Join(home, ".claude/skills"), 0o755); err != nil {
				t.Fatal(err)
			}
			arrange(home)
			if got := state(t, i, "claudecode"); got != Foreign {
				t.Fatalf("got %s", got)
			}
			if err := i.InstallSkill("claudecode"); !errors.Is(err, ErrForeign) {
				t.Fatalf("install: %v", err)
			}
			if err := i.RemoveSkill("claudecode"); !errors.Is(err, ErrForeign) {
				t.Fatalf("remove: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(home, ".claude/skills/asx")); err != nil {
				t.Fatalf("foreign entry touched: %v", err)
			}
		})
	}
}

func TestCommandLinksToTheBundledBinaryAndLeavesAnExistingCommandAlone(t *testing.T) {
	i, _ := setup(t)
	if s, err := i.CLIState(); err != nil || s != Absent {
		t.Fatalf("got %s, %v", s, err)
	}
	if err := i.InstallCLI(); err != nil {
		t.Fatal(err)
	}
	if s, _ := i.CLIState(); s != Installed {
		t.Fatalf("got %s", s)
	}
	if err := i.RemoveCLI(); err != nil {
		t.Fatal(err)
	}
	if s, err := i.CLIState(); err != nil || s != Absent {
		t.Fatalf("after removal: %s, %v", s, err)
	}
	other, _ := setup(t)
	write(t, other.CLIPath(), "copied by make install")
	if s, _ := other.CLIState(); s != Foreign {
		t.Fatalf("got %s", s)
	}
	if err := errors.Join(other.InstallCLI(), other.RemoveCLI()); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(other.CLIPath()); string(data) != "copied by make install" {
		t.Fatalf("existing command touched: %q", data)
	}
}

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

func modelAgent(name string) model.Agent { return model.Agent(name) }
