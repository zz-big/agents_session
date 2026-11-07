package sqlite

import (
	"asx/internal/model"
	"asx/internal/store"
	"asx/internal/store/storetest"
	"context"
	"path/filepath"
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
	if _, err = db.db.Exec("CREATE TRIGGER fail_item BEFORE INSERT ON records WHEN NEW.kind='item' BEGIN SELECT RAISE(ABORT,'injected'); END"); err != nil {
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
	if _, err = db.db.Exec("PRAGMA user_version=999; CREATE TABLE obsolete(x)"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path, ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var n int
	if err = s.(*database).db.QueryRow("PRAGMA user_version").Scan(&n); err != nil || n != schemaVersion {
		t.Fatalf("version %d %v", n, err)
	}
}
func TestFTSReplacementAndSourceReset(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "fts.db"), ReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st := store.SourceState{Ref: model.SourceRef{Agent: "codex", Path: "/a"}}
	k := model.SessionKey{Agent: "codex", NativeID: "s"}
	text := "original text"
	b := model.Batch{Sessions: []model.Session{{Key: k}}, Items: []model.Item{{Session: k, Text: &text}}}
	if err = s.Apply(ctx, st, b); err != nil {
		t.Fatal(err)
	}
	text = "replacement text"
	if err = s.Apply(ctx, st, b); err != nil {
		t.Fatal(err)
	}
	db := s.(*database)
	var count int
	if err = db.db.QueryRow("SELECT count(*) FROM items_fts WHERE items_fts MATCH 'original'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("stale FTS %d %v", count, err)
	}
	if err = db.db.QueryRow("SELECT count(*) FROM items_fts WHERE items_fts MATCH 'replacement'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("new FTS %d %v", count, err)
	}
	if err = s.ResetSource(ctx, st.Ref); err != nil {
		t.Fatal(err)
	}
	if err = db.db.QueryRow("SELECT count(*) FROM items_fts").Scan(&count); err != nil || count != 0 {
		t.Fatal("FTS survived reset")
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
