package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"asx/internal/install"
	"asx/internal/model"
)

func TestIntegrationsListEveryAgentWithItsSkillPathAndInstallingASkillAlsoLinksTheCommand(t *testing.T) {
	home := t.TempDir()
	cli := filepath.Join(t.TempDir(), "asx")
	if err := os.WriteFile(cli, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	agents := []Agent{{Agent: "claudecode", DisplayName: "Claude Code"}, {Agent: "codex", DisplayName: "Codex"}, {Agent: "kimi", DisplayName: "Kimi"}, {Agent: "toy", DisplayName: "Toy"}}
	roots := map[model.Agent]string{"claudecode": ".claude/skills", "codex": ".agents/skills", "kimi": ".agents/skills"}
	d := NewDesktop(nil, nil, nil, agents, nil, install.New(home, []byte("---\nname: asx\n---\n"), cli, roots), nil, nil)
	got, err := d.Integrations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Command.State != "absent" || len(got.Skills) != 4 || got.Skills[0].State != "absent" || got.Skills[3].State != "unsupported" {
		t.Fatalf("before: %+v", got)
	}
	if want := filepath.Join(home, ".agents", "skills", "asx"); got.Skills[1].Path != want || got.Skills[2].Path != want || got.Skills[3].Path != "" {
		t.Fatalf("paths: %+v", got.Skills)
	}
	got, err = d.InstallSkill(context.Background(), "claudecode")
	if err != nil {
		t.Fatal(err)
	}
	if got.Command.State != "installed" || got.Skills[0].State != "installed" {
		t.Fatalf("after: %+v", got)
	}
	got, err = d.RemoveSkill(context.Background(), "claudecode")
	if err != nil || got.Skills[0].State != "absent" || got.Command.State != "installed" {
		t.Fatalf("removed: %+v, %v", got, err)
	}
}

func TestEnsureCommandLinksTheBundledCommand(t *testing.T) {
	cli := filepath.Join(t.TempDir(), "asx")
	if err := os.WriteFile(cli, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := NewDesktop(nil, nil, nil, nil, nil, install.New(t.TempDir(), []byte("---\nname: asx\n---\n"), cli, nil), nil, nil)
	if err := EnsureCommand(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if got, err := d.Integrations(context.Background()); err != nil || got.Command.State != "installed" {
		t.Fatalf("command %+v %v", got.Command, err)
	}
}
