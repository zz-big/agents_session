package app

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"asx/internal/model"
	"asx/internal/store/storetest"
)

func TestOpenCodeSessionsAreCapturedFromSnapshotsThatStopRemoves(t *testing.T) {
	cfg := settings(t)
	dir := filepath.Join(cfg.Home, ".local", "share", "opencode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "opencode.db")+"?_pragma=journal_mode(wal)&_pragma=wal_autocheckpoint(0)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, parent_id TEXT, directory TEXT NOT NULL, title TEXT, version TEXT NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL)`,
		`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, type TEXT NOT NULL, seq INTEGER NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL)`,
		`CREATE TABLE session_part (message_id TEXT NOT NULL, session_id TEXT NOT NULL, ordinal INTEGER NOT NULL, type TEXT NOT NULL, call_id TEXT, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL)`,
		`INSERT INTO session_v2 VALUES ('session-oc', NULL, '/workspace/demo', 'Demo', '2.3.0', 1767225600000, 1767225600000)`,
		`INSERT INTO session_message VALUES ('msg-1', 'session-oc', 'user', 1, 1767225601000, 1767225601000, '{"text":"hello"}')`,
		`INSERT INTO session_message VALUES ('msg-2', 'session-oc', 'assistant', 2, 1767225602000, 1767225602000, '{"content":[{"type":"text","text":"hi"}]}')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	c, err := New(cfg, WithoutRemote, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Desktop.SelectProjects(context.Background(), []string{"/workspace/demo"}); err != nil {
		t.Fatal(err)
	}
	c.Start()
	key := model.SessionKey{Agent: "opencode", NativeID: "session-oc"}
	eventually(t, func() bool {
		got, err := storetest.ReadSession(context.Background(), c.store, key)
		return err == nil && len(got.Items) == 2
	})
	if _, err := db.Exec(`INSERT INTO session_message VALUES ('msg-3', 'session-oc', 'idle', 3, 1767225603000, 1767225603000, '{"outcome":"succeeded"}')`); err != nil {
		t.Fatal(err)
	}
	c.Control.ReconcileNow()
	eventually(t, func() bool {
		got, err := storetest.ReadSession(context.Background(), c.store, key)
		return err == nil && len(got.Turns) == 1 && got.Turns[0].End == model.TurnCompleted
	})
	if err := c.Stop(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(cfg.DataDir, "snapshots"))
	if runtime.GOOS == "windows" && len(entries) == 1 && entries[0].Name() == ".lock" {
		entries = nil
	}
	if err != nil || len(entries) != 0 {
		t.Fatalf("snapshots left after stop: %v %v", entries, err)
	}
	agentFiles, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range agentFiles {
		if e.Name() != "opencode.db" && e.Name() != "opencode.db-wal" && e.Name() != "opencode.db-shm" {
			t.Errorf("capture created %s in the agent directory", e.Name())
		}
	}
}
