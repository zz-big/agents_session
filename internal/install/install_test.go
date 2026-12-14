package install

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"asx/internal/model"
)

var roots = map[model.Agent]string{"claudecode": ".claude/skills", "codex": ".agents/skills", "kimi": ".agents/skills", "toy": ""}

var skill = []byte("---\nname: asx\ndescription: fake skill\n---\nbody\n")

func setup(t *testing.T) (*Installer, string) {
	t.Helper()
	home := t.TempDir()
	cli := filepath.Join(t.TempDir(), "asx")
	if err := os.WriteFile(cli, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	return New(home, skill, cli, roots), home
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

func TestSkillFromAnOlderAsxIsOutdatedAndInstallReplacesIt(t *testing.T) {
	i, home := setup(t)
	path := filepath.Join(home, ".claude/skills/asx/SKILL.md")
	write(t, path, "---\nname: asx\ndescription: old\n---\n")
	if got := state(t, i, "claudecode"); got != Outdated {
		t.Fatalf("got %s", got)
	}
	if err := i.InstallSkill("claudecode"); err != nil {
		t.Fatal(err)
	}
	if got := state(t, i, "claudecode"); got != Installed {
		t.Fatalf("got %s", got)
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
			if err := os.Symlink(filepath.Join(home, "elsewhere"), filepath.Join(home, ".claude/skills/asx")); err != nil {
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

func TestSkillLinkedByMakeInstallCountsAsAsxAndIsRemovedAsALink(t *testing.T) {
	i, home := setup(t)
	shared := filepath.Join(home, ".agents/skills/asx")
	write(t, filepath.Join(shared, "SKILL.md"), string(skill))
	link := filepath.Join(home, ".claude/skills/asx")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, link); err != nil {
		t.Fatal(err)
	}
	if got := state(t, i, "claudecode"); got != Installed {
		t.Fatalf("got %s", got)
	}
	if err := i.RemoveSkill("claudecode"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("link left: %v", err)
	}
	if _, err := os.Stat(filepath.Join(shared, "SKILL.md")); err != nil {
		t.Fatalf("shared skill removed with the link: %v", err)
	}
}

func TestAgentsDeclaringNoSkillFolderAreUnsupported(t *testing.T) {
	i, _ := setup(t)
	if got := state(t, i, "toy"); got != Unsupported {
		t.Fatalf("got %s", got)
	}
	if err := i.InstallSkill("toy"); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("got %v", err)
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
	other, home2 := setup(t)
	write(t, filepath.Join(home2, ".local/bin/asx"), "copied by make install")
	if s, _ := other.CLIState(); s != Foreign {
		t.Fatalf("got %s", s)
	}
	if err := other.InstallCLI(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(home2, ".local/bin/asx")); string(data) != "copied by make install" {
		t.Fatalf("existing command replaced: %q", data)
	}
}

func TestCommandIsUnsupportedWithoutABundledBinary(t *testing.T) {
	i := New(t.TempDir(), skill, "", roots)
	if s, _ := i.CLIState(); s != Unsupported {
		t.Fatalf("got %s", s)
	}
	if err := i.InstallCLI(); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
}

func modelAgent(name string) model.Agent { return model.Agent(name) }

func TestAgentsDeclaringTheSameFolderShareOneInstall(t *testing.T) {
	i, _ := setup(t)
	if err := i.InstallSkill("kimi"); err != nil {
		t.Fatal(err)
	}
	if got := state(t, i, "codex"); got != Installed {
		t.Fatalf("codex after installing for kimi: %s", got)
	}
	if err := i.RemoveSkill("codex"); err != nil {
		t.Fatal(err)
	}
	if got := state(t, i, "kimi"); got != Absent {
		t.Fatalf("kimi after removing for codex: %s", got)
	}
}
