package main

import (
	"path/filepath"
	"strings"
	"testing"

	"asx/internal/service"
)

func TestStatusSumsUpEachAgentOnOneLineAndListsWhereOnlyWithDetails(t *testing.T) {
	cfg := settings(t)
	d := depsFor(cfg)
	main := strings.ReplaceAll(string(fixture(t, "claudecode", "main")), `"version":"2.1.0"`, `"version":"99.1.0"`)
	for _, name := range []string{"session-a", "session-b"} {
		put(t, filepath.Join(cfg.Home, ".claude/projects/example", name+".jsonl"), []byte(main+`{"type":"brand-new"}`+"\n"))
	}
	put(t, filepath.Join(cfg.Home, ".codex/sessions/2026/01/01/rollout-main.jsonl"), fixture(t, "codex", "old"))
	if before := string(successful(t, d, "status")); !strings.Contains(before, "claudecode  installed\n") || strings.Contains(before, " ok\n") {
		t.Fatalf("nothing is known to be ok before the first capture:\n%s", before)
	}
	successful(t, d, "projects", "add", "/Users/me/team/project", "/workspace/demo")
	successful(t, d, "capture")

	text := string(successful(t, d, "status"))
	for _, line := range []string{
		"codex       ok\n",
		"claudecode  1 unknown kind, version 99.1.0 is newer than the verified ",
		"kimi        not installed\n",
		"asx status --details\n",
	} {
		if !strings.Contains(text, line) {
			t.Errorf("status lacks %q:\n%s", line, text)
		}
	}
	if strings.Contains(text, "brand-new") || strings.Contains(text, "session-a") {
		t.Errorf("status lists details unasked:\n%s", text)
	}
	details := string(successful(t, d, "status", "--details"))
	for _, part := range []string{"codex installed=true version=0.118.0 verified=", "claudecode installed=true version=99.1.0 verified=", "grokbuild installed=false version=unknown path=", "unknown claudecode brand-new in 2 sources\n", "session-a.jsonl [kind:brand-new]", "session-b.jsonl [kind:brand-new]"} {
		if !strings.Contains(details, part) {
			t.Errorf("details lack %q:\n%s", part, details)
		}
	}
	for _, a := range decode[statusView](t, successful(t, d, "status", "--json")).Agents {
		h := a.Health
		if want := a.Agent != "claudecode"; h.OK() != want || (!want && h.UnknownKinds[0] != service.UnknownKind{Kind: "brand-new", Sources: 2}) {
			t.Errorf("%s health %+v", a.Agent, h)
		}
	}
}
