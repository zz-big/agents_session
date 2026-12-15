package app

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"asx/internal/model"
	"asx/internal/store/storetest"
)

func TestAntigravitySessionWrittenBeforeItsSummaryIsCapturedWithItsTitleOnTheNextStep(t *testing.T) {
	cfg := settings(t)
	dir := filepath.Join(cfg.Home, ".gemini", "antigravity")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "conversation_summaries.db")+"?_pragma=journal_mode(wal)&_pragma=wal_autocheckpoint(0)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE conversation_summaries (conversation_id text PRIMARY KEY, title text NOT NULL, workspace_uris text NOT NULL, parent_conversation_id text NOT NULL, app_data_dir text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "brain", "session-ag", ".system_generated", "logs", "transcript_full.jsonl")
	prompt := []byte(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-01-01T00:00:00Z","content":"hello"}` + "\n")
	put(t, path, prompt)
	c, err := New(cfg, WithoutRemote, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Desktop.SelectProjects(context.Background(), []string{"/workspace/demo"}); err != nil {
		t.Fatal(err)
	}
	c.Start()
	eventually(t, func() bool { s := c.Control.Status(); return s.LastReconcile != nil && s.PendingParses == 0 })
	if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES ('session-ag', 'Greeting', '["file:///workspace/demo"]', '', 'antigravity')`); err != nil {
		t.Fatal(err)
	}
	put(t, path, append(prompt, `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-01-01T00:00:01Z","content":"hi"}`+"\n"...))
	eventually(t, func() bool {
		got, err := storetest.ReadSession(context.Background(), c.store, model.SessionKey{Agent: "antigravity", NativeID: "session-ag"})
		return err == nil && len(got.Items) == 2 && got.Title != nil && *got.Title == "Greeting"
	})
	if err := c.Stop(); err != nil {
		t.Fatal(err)
	}
}
