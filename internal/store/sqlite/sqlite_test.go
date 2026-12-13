package sqlite

import (
	"asx/internal/model"
	"asx/internal/store"
	"asx/internal/store/storetest"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestContract(t *testing.T) {
	storetest.Run(t, func(t *testing.T) store.Store {
		s, err := Open(filepath.Join(t.TempDir(), "test.db"), ReadWrite)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	})
}
func TestReadOnlyAndReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	if s, err := Open(path, ReadOnly); err == nil {
		s.Close()
		t.Fatal("created missing database")
	}
	rw, err := Open(path, ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	defer rw.Close()
	ro, err := Open(path, ReadOnly)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	st := store.SourceState{Ref: model.SourceRef{Agent: "codex", Path: "/sample"}, Cursor: model.Cursor("saved")}
	if err = rw.Apply(ctx, st, model.Batch{}); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := ro.SourceState(ctx, st.Ref); err != nil || !ok || string(got.Cursor) != "saved" {
		t.Fatalf("read-only: %+v %v %v", got, ok, err)
	}
	if err = ro.Apply(ctx, st, model.Batch{}); err == nil {
		t.Fatal("read-only accepted write")
	}
}
func TestApplyRollsBack(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"), ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	db := s.(*database)
	st := store.SourceState{Ref: model.SourceRef{Agent: "codex", Path: "/sample"}, Cursor: model.Cursor("old")}
	if err = s.Apply(ctx, st, model.Batch{}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.w.Exec("CREATE TRIGGER fail_item BEFORE INSERT ON items BEGIN SELECT RAISE(ABORT,'injected'); END"); err != nil {
		t.Fatal(err)
	}
	k := model.SessionKey{Agent: "codex", NativeID: "s"}
	st.Cursor = model.Cursor("new")
	if err = s.Apply(ctx, st, model.Batch{Sessions: []model.Session{{Key: k}}, Items: []model.Item{{Session: k}}}); err == nil {
		t.Fatal("expected failure")
	}
	got, _, _ := s.SourceState(ctx, st.Ref)
	if string(got.Cursor) != "old" {
		t.Fatal("cursor advanced")
	}
	if _, err = s.GetSession(ctx, k); err == nil {
		t.Fatal("partial session committed")
	}
}
func TestSchemaVersionRebuild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(path, ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	db := s.(*database)
	if _, err = db.w.Exec("PRAGMA user_version=999; CREATE TABLE obsolete(x)"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path, ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var n int
	if err = s.(*database).w.QueryRow("PRAGMA user_version").Scan(&n); err != nil || n != schemaVersion {
		t.Fatalf("version %d %v", n, err)
	}
}

func TestSearchIndexFollowsReplacementAndReset(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "fts.db"), ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st := store.SourceState{Ref: model.SourceRef{Agent: "codex", Path: "/a"}}
	k := model.SessionKey{Agent: "codex", NativeID: "s"}
	text := "original text"
	b := model.Batch{Sessions: []model.Session{{Key: k}}, Items: []model.Item{{Session: k, Kind: model.ItemUserMessage, Text: &text}}}
	if err = s.Apply(ctx, st, b); err != nil {
		t.Fatal(err)
	}
	text = "replacement text"
	if err = s.Apply(ctx, st, b); err != nil {
		t.Fatal(err)
	}
	hits := func(q string) int {
		t.Helper()
		page, err := s.Search(ctx, store.SearchQuery{Text: q})
		if err != nil {
			t.Fatal(err)
		}
		return len(page.Hits)
	}
	if n := hits("original"); n != 0 {
		t.Fatalf("stale index: %d hits for replaced text", n)
	}
	if n := hits("replacement"); n != 1 {
		t.Fatalf("new text: %d hits, want 1", n)
	}
	b.Items[0].Kind = model.ItemCompaction
	if err = s.Apply(ctx, st, b); err != nil {
		t.Fatal(err)
	}
	if n := hits("replacement"); n != 0 {
		t.Fatalf("unsearchable kind still indexed: %d hits", n)
	}
	b.Items[0].Kind = model.ItemUserMessage
	if err = s.Apply(ctx, st, b); err != nil {
		t.Fatal(err)
	}
	if err = s.ResetSource(ctx, st.Ref); err != nil {
		t.Fatal(err)
	}
	if n := hits("replacement"); n != 0 {
		t.Fatalf("index survived reset: %d hits", n)
	}
}

func TestTimestampPrecision(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "time.db"), ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	instant := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.FixedZone("offset", 3600))
	k := model.SessionKey{Agent: "codex", NativeID: "s"}
	st := store.SourceState{Ref: model.SourceRef{Agent: "codex", Path: "/a"}, Fingerprint: model.Fingerprint{ModTime: instant}}
	if err = s.Apply(ctx, st, model.Batch{Sessions: []model.Session{{Key: k, StartedAt: &instant}}}); err != nil {
		t.Fatal(err)
	}
	d, err := s.GetSession(ctx, k)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Session.StartedAt.Equal(instant.Truncate(time.Millisecond)) || d.Session.StartedAt.Location() != time.UTC {
		t.Fatal("timestamp not UTC milliseconds")
	}
	saved, _, err := s.SourceState(ctx, st.Ref)
	if err != nil || !saved.Fingerprint.ModTime.Equal(instant) {
		t.Fatal("filesystem precision lost")
	}
}

func TestReadsDoNotWaitForWriter(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "test.db"), ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	k := model.SessionKey{Agent: "codex", NativeID: "s"}
	text := "committed words"
	st := store.SourceState{Ref: model.SourceRef{Agent: "codex", Path: "/a"}}
	if err = s.Apply(context.Background(), st, model.Batch{Sessions: []model.Session{{Key: k}},
		Items: []model.Item{{Session: k, Kind: model.ItemUserMessage, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	tx, err := s.(*database).w.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM sessions"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	page, err := s.Search(ctx, store.SearchQuery{Text: "committed"})
	if err != nil || len(page.Hits) != 1 {
		t.Fatalf("search during a write: %+v %v", page, err)
	}
	if _, err = s.GetSession(ctx, k); err != nil {
		t.Fatalf("read during a write: %v", err)
	}
}

func TestReadOnlyRejectsSchemaMismatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(path, ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	db := s.(*database)
	if _, err := db.w.Exec("PRAGMA user_version=999"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if ro, err := Open(path, ReadOnly); err == nil {
		ro.Close()
		t.Fatal("accepted incompatible schema")
	} else if !strings.Contains(err.Error(), "rebuild") {
		t.Fatalf("schema error: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("read-only open modified the database")
	}
}

func TestClosedWriterLeavesDatabaseReadableWithoutWriteAccess(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	rw, err := Open(path, ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	st := store.SourceState{Ref: model.SourceRef{Agent: "codex", Path: "/sample"}, Cursor: model.Cursor("saved")}
	if err = rw.Apply(ctx, st, model.Batch{}); err != nil {
		t.Fatal(err)
	}
	if err = rw.Close(); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); err != nil {
			t.Fatalf("closing the writer removed %s: %v", suffix, err)
		}
	}
	if err = os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	ro, err := Open(path, ReadOnly)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if got, ok, err := ro.SourceState(ctx, st.Ref); err != nil || !ok || string(got.Cursor) != "saved" {
		t.Fatalf("read without write access: %+v %v %v", got, ok, err)
	}
}
