package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"asx/internal/service"
	"asx/internal/store"
)

func TestProjectSelectionDefaultEmptyAndSharedTitleBackfill(t *testing.T) {
	cfg := settings(t)
	a := fixture(t, "recent")
	b := bytes.ReplaceAll(a, []byte("session-main"), []byte("session-b"))
	b = bytes.ReplaceAll(b, []byte("/workspace/demo"), []byte("/workspace/other"))
	put(t, source(cfg), a)
	put(t, filepath.Join(filepath.Dir(source(cfg)), "rollout-b.jsonl"), b)
	put(t, filepath.Join(cfg.Home, ".codex/session_index.jsonl"), []byte("{\"id\":\"session-main\",\"thread_name\":\"Project A\",\"updated_at\":\"2026-01-01T00:01:00Z\"}\n{\"id\":\"session-b\",\"thread_name\":\"Project B\",\"updated_at\":\"2026-01-01T00:01:00Z\"}\n"))
	c, err := New(cfg, WithoutRemote, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	c.Start()
	idle(t, c)
	ctx := context.Background()
	counts, err := c.store.Counts(ctx)
	if err != nil || counts.Sessions != 0 || counts.Sources != 0 {
		t.Fatalf("unselected capture: %+v %v", counts, err)
	}
	c.Control.Resume()
	c.Control.ReconcileNow()
	idle(t, c)
	snapshot, err := c.scope.Refresh(ctx)
	shown, shownErr := c.Desktop.Projects(ctx, "")
	if err != nil || shownErr != nil || len(snapshot.Projects) != 0 || len(snapshot.Selected) != 0 || len(shown.Selected) != 0 {
		t.Fatalf("unselected snapshot: %+v %v", snapshot, err)
	}
	counts, _ = c.store.Counts(ctx)
	if counts.Sources != 0 {
		t.Fatal("discovery wrote source state")
	}
	if _, err := c.Desktop.SelectProjects(ctx, []string{"/workspace/demo"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool {
		d, err := detail(c, "session-main")
		return err == nil && d.Title != nil && *d.Title == "Project A"
	})
	idle(t, c)
	if _, err := detail(c, "session-b"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unselected project captured: %v", err)
	}
	if _, err := c.Desktop.SelectProjects(ctx, []string{}); err != nil {
		t.Fatal(err)
	}
	idle(t, c)
	if _, err := detail(c, "session-main"); err != nil {
		t.Fatal("deselect deleted history")
	}
	if _, err := c.Desktop.SelectProjects(ctx, []string{"/workspace/other"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool {
		d, err := detail(c, "session-b")
		return err == nil && d.Title != nil && *d.Title == "Project B"
	})
	idle(t, c)
	d, err := detail(c, "session-main")
	if err != nil || d.Title == nil || *d.Title != "Project A" {
		t.Fatal("shared replay deleted retained title")
	}
	page, err := c.Desktop.Sessions(ctx, "", service.SessionsRequest{Project: "/workspace/other"})
	if err != nil || len(page.Sessions) != 1 || page.Sessions[0].Session.NativeID != "session-b" {
		t.Fatalf("selected view: %+v %v", page, err)
	}
	if err := c.Stop(); err != nil {
		t.Fatal(err)
	}
	c, err = New(cfg, WithoutRemote, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	if paths := c.scope.Snapshot().Selected; len(paths) != 1 || paths[0] != "/workspace/other" {
		t.Fatalf("restart selection: %v", paths)
	}
	c.Start()
	idle(t, c)
}
func TestProjectUnknownSourceNeverFallsBackToCapture(t *testing.T) {
	cfg := settings(t)
	put(t, source(cfg), []byte("{\"type\":\"session_meta\",\"payload\":{\"id\":\"unknown\"}}\n"))
	c, err := New(cfg, WithoutRemote, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	c.Start()
	idle(t, c)
	snapshot, err := c.scope.Refresh(context.Background())
	if err != nil || len(snapshot.Issues) == 0 || len(snapshot.Projects) != 0 {
		t.Fatalf("unknown: %+v %v", snapshot, err)
	}
	counts, _ := c.store.Counts(context.Background())
	if counts.Sources != 0 || counts.Sessions != 0 {
		t.Fatal("unknown source captured")
	}
}
func TestProjectSettingsCorruptionFailsStartupWithoutRebuildingHistory(t *testing.T) {
	cfg := settings(t)
	put(t, filepath.Join(cfg.DataDir, "projects.json"), []byte("invalid"))
	if c, err := New(cfg, WithoutRemote, nil); err == nil {
		c.Stop()
		t.Fatal("corrupt selection accepted")
	}
	if err := os.WriteFile(filepath.Join(cfg.DataDir, "projects.json"), []byte("{\"projects\":[]}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := New(cfg, WithoutRemote, nil)
	if err != nil {
		t.Fatalf("failed startup leaked lock: %v", err)
	}
	c.Stop()
}
