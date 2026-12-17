package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"asx/internal/install"
	"asx/internal/model"
)

func TestUninstallChangesNothingUntilTheNodeIsSignedOutOrTheUserSkipsIt(t *testing.T) {
	home, ctx := t.TempDir(), context.Background()
	cli := filepath.Join(t.TempDir(), "asx")
	if err := os.WriteFile(cli, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	installer := install.New("asx", home, []byte("---\nname: asx\n---\n"), cli, map[model.Agent]string{"codex": ".agents/skills", "kimi": ".agents/skills", "claudecode": ".claude/skills"})
	foreign := filepath.Join(home, ".claude/skills/asx/SKILL.md")
	if err := errors.Join(installer.InstallCLI(), installer.InstallSkill("codex"), os.MkdirAll(filepath.Dir(foreign), 0o755), os.WriteFile(foreign, []byte("mine"), 0o644)); err != nil {
		t.Fatal(err)
	}
	shell, erased := &fakeShell{}, 0
	d := NewDesktop(DesktopDeps{Agents: []Agent{{Agent: "codex"}, {Agent: "kimi"}, {Agent: "claudecode"}}, Installer: installer, Shell: shell,
		Remote: &fakeHost{fail: errors.New("offline")}, Bundle: "/Applications/asx.app", EraseData: func() error { erased++; return nil }})
	states := func() [2]install.State {
		t.Helper()
		skill, err := installer.SkillState("codex")
		command, commandErr := installer.CLIState()
		if err := errors.Join(err, commandErr); err != nil {
			t.Fatal(err)
		}
		return [2]install.State{skill, command}
	}

	got, err := d.Uninstall(ctx, UninstallRequest{DeleteData: true})
	if err != nil || got.SignOutError != "offline" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if states() != [2]install.State{install.Installed, install.Installed} || erased != 0 || shell.quits != 0 {
		t.Fatalf("a failed sign-out changed something: %v, erased %d, quits %d", states(), erased, shell.quits)
	}

	shell.trashErr = errors.New("not allowed")
	if got, err = d.Uninstall(ctx, UninstallRequest{SkipSignOut: true}); err != nil || got.TrashError != "not allowed" || shell.quits != 0 {
		t.Fatalf("got %+v, %v, quits %d; want the app to stay open and say it is not in the trash", got, err, shell.quits)
	}
	shell.trashErr = nil
	if got, err = d.Uninstall(ctx, UninstallRequest{SkipSignOut: true}); err != nil || got.SignOutError != "" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if states() != [2]install.State{install.Absent, install.Absent} || erased != 0 || shell.quits != 1 || len(shell.acted) != 1 || shell.acted[0] != "/Applications/asx.app" {
		t.Fatalf("states %v, erased %d, quits %d, trashed %v", states(), erased, shell.quits, shell.acted)
	}
	if data, err := os.ReadFile(foreign); err != nil || string(data) != "mine" {
		t.Fatalf("foreign skill touched: %q, %v", data, err)
	}
}
