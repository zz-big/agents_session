package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"asx/internal/app"
	"asx/internal/config"
)

func seeded(t *testing.T) config.Config {
	t.Helper()
	cfg := settings(t)
	put(t, filepath.Join(cfg.Home, ".codex/sessions/2026/01/01/rollout-main.jsonl"), fixture(t, "codex", "old"))
	put(t, filepath.Join(cfg.Home, ".claude/projects/example/session-main.jsonl"), fixture(t, "claudecode", "main"))
	put(t, filepath.Join(cfg.Home, ".claude/projects/example/session-main/subagents/agent-worker.jsonl"), fixture(t, "claudecode", "child"))
	return cfg
}

type projectListing struct {
	Projects []projectRow   `json:"projects"`
	Issues   []projectIssue `json:"issues"`
}

func selectedProjects(l projectListing) []string {
	var out []string
	for _, p := range l.Projects {
		out = append(out, p.Cwd)
	}
	return out
}

func TestProjectsAddCaptureThenQuery(t *testing.T) {
	cfg := seeded(t)
	d := depsFor(cfg)
	d.cwd = "/Users/me/team"
	listing := decode[projectListing](t, successful(t, d, "projects", "--json"))
	if len(listing.Projects) != 0 {
		t.Fatalf("discovery %+v", listing)
	}
	code, _, stderr := invoke(t, d, "capture")
	if code != 1 || !strings.Contains(stderr, "asx projects add") {
		t.Fatalf("capture without projects: %d %s", code, stderr)
	}
	added := decode[projectListing](t, successful(t, d, "projects", "add", "project", "--json"))
	if got := selectedProjects(added); !reflect.DeepEqual(got, []string{"/Users/me/team/project"}) || !added.Projects[0].Available {
		t.Fatalf("relative add selected %+v", added)
	}
	progress := decode[struct {
		Agents []agentProgress `json:"agents"`
	}](t, successful(t, d, "capture", "--json"))
	if len(progress.Agents) != 6 {
		t.Fatalf("capture summary %+v", progress)
	}
	page := decode[struct {
		Sessions []sessionRow `json:"sessions"`
	}](t, successful(t, d, "list", "--subagents", "all", "--json"))
	if len(page.Sessions) != 2 {
		t.Fatalf("captured %d sessions, want the selected project's 2", len(page.Sessions))
	}
	for _, s := range page.Sessions {
		if s.Agent != "claudecode" {
			t.Fatalf("unselected project captured: %s/%s", s.Agent, s.SessionID)
		}
	}
	if text := string(successful(t, d, "projects")); text != "/Users/me/team/project  claudecode\n" {
		t.Fatalf("projects text:\n%s", text)
	}
	status := decode[statusView](t, successful(t, d, "status", "--json"))
	if !reflect.DeepEqual(status.Projects.Selected, []string{"/Users/me/team/project"}) || status.Database.Counts == nil || status.Database.Counts.Sessions != 2 {
		t.Fatalf("status %+v", status)
	}
	removed := decode[projectListing](t, successful(t, d, "projects", "remove", "/Users/me/team/project", "--json"))
	if len(selectedProjects(removed)) != 0 {
		t.Fatal("remove kept the project")
	}
	if page := decode[struct {
		Sessions []sessionRow `json:"sessions"`
	}](t, successful(t, d, "list", "--subagents", "all", "--json")); len(page.Sessions) != 2 {
		t.Fatal("removing a project deleted its history")
	}
	if text := string(successful(t, d, "projects", "add", "/Users/me/elsewhere")); text != "/Users/me/elsewhere  no sessions yet\n" {
		t.Fatalf("folder without sessions:\n%s", text)
	}
}

func TestProjectCoversSessionsInSubdirectories(t *testing.T) {
	cfg := seeded(t)
	d := depsFor(cfg)
	added := decode[projectListing](t, successful(t, d, "projects", "add", "/Users/me", "--json"))
	if len(added.Projects) != 1 || !reflect.DeepEqual(added.Projects[0].Agents, []string{"claudecode"}) {
		t.Fatalf("parent folder %+v", added)
	}
	successful(t, d, "capture")
	page := decode[struct {
		Sessions []sessionRow `json:"sessions"`
	}](t, successful(t, d, "list", "--json"))
	if len(page.Sessions) != 1 || page.Sessions[0].Agent != "claudecode" {
		t.Fatalf("subdirectory sessions %+v", page.Sessions)
	}
}

func TestProjectsListingWritesNothing(t *testing.T) {
	cfg := seeded(t)
	before := directoryState(t, cfg.DataDir)
	successful(t, depsFor(cfg), "projects", "--json")
	if !reflect.DeepEqual(before, directoryState(t, cfg.DataDir)) {
		t.Fatal("listing projects changed the data directory")
	}
}

func TestCaptureRefusedWhileAnotherWriterRuns(t *testing.T) {
	cfg := seeded(t)
	core, err := app.New(cfg, withoutRemote, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer core.Stop()
	d := depsFor(cfg)
	for _, args := range [][]string{{"capture"}, {"projects", "add", "/workspace/demo"}} {
		code, out, stderr := invoke(t, d, args...)
		if code != 1 || len(out) != 0 || !strings.Contains(stderr, "quit the asx app") {
			t.Fatalf("%v with a running writer: %d %s", args, code, stderr)
		}
	}
	listing := decode[projectListing](t, successful(t, d, "projects", "--json"))
	if listing.Projects == nil || len(listing.Issues) != 0 {
		t.Fatal("listing needs the write lock")
	}
}

func TestCaptureWatchStopsOnInterrupt(t *testing.T) {
	cfg := seeded(t)
	d := depsFor(cfg)
	successful(t, d, "projects", "add", "/workspace/demo")
	interrupted := false
	d.interrupt = func(ctx context.Context) (context.Context, context.CancelFunc) {
		interrupted = true
		stopped, cancel := context.WithCancel(ctx)
		cancel()
		return stopped, cancel
	}
	out := string(successful(t, d, "capture", "--watch"))
	if !interrupted || !strings.Contains(out, "watching") || !strings.Contains(out, "codex sources=1 errors=0") {
		t.Fatalf("watch output:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "asx.lock")); err != nil {
		t.Fatal(err)
	}
	successful(t, d, "capture")
}

func TestProjectsTextSummarizesChangesAndIssues(t *testing.T) {
	cfg := seeded(t)
	put(t, filepath.Join(cfg.Home, ".codex/sessions/2026/01/01/rollout-headerless.jsonl"), []byte("{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_started\"}}\n"))
	d := depsFor(cfg)
	listing := decode[projectListing](t, successful(t, d, "projects", "--json"))
	if len(listing.Issues) != 1 {
		t.Fatalf("issues %+v", listing.Issues)
	}
	text := string(successful(t, d, "projects"))
	if !strings.Contains(text, "no projects selected; asx projects add <dir> selects one") || strings.Contains(text, "rollout-headerless") || !strings.Contains(text, "1 source without a known project (asx projects --json lists them)") {
		t.Fatalf("listing text:\n%s", text)
	}
	text = string(successful(t, d, "projects", "add", "/Users/me/team/project"))
	want := "/Users/me/team/project  claudecode\n1 source without a known project (asx projects --json lists them)\n"
	if text != want {
		t.Fatalf("add text:\n%s\nwant:\n%s", text, want)
	}
}
