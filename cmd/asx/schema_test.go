package main

import (
	"bytes"
	"database/sql"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestSchemaMismatchIsReadOnlyAndStatusFinding(t *testing.T) {
	cfg := settings(t)
	db, err := sql.Open("sqlite", cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version=999; CREATE TABLE obsolete(x)"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before := directoryState(t, cfg.DataDir)
	d := depsFor(cfg)
	for _, args := range [][]string{{"list"}, {"search", "prompt"}, {"read", "codex/missing"}, {"stats"}, {"export", "codex/missing"}} {
		code, out, stderr := invoke(t, d, args...)
		if code != 1 || len(out) != 0 || !strings.Contains(stderr, "rebuild") {
			t.Fatalf("mismatch %v: %d %s", args, code, stderr)
		}
	}
	report := decode[statusView](t, successful(t, d, "status", "--json"))
	if report.Database.Readable || report.Database.Error == nil || !strings.Contains(*report.Database.Error, "rebuild") {
		t.Fatal("status failed to report incompatible schema")
	}
	if !reflect.DeepEqual(before, directoryState(t, cfg.DataDir)) {
		t.Fatal("schema check changed database")
	}
}
func TestCorruptDatabaseStatusContinuesDetection(t *testing.T) {
	cfg := settings(t)
	if err := os.WriteFile(cfg.DBPath, bytes.Repeat([]byte("invalid"), 100), 0600); err != nil {
		t.Fatal(err)
	}
	report := decode[statusView](t, successful(t, depsFor(cfg), "status", "--json"))
	if report.Database.Readable || report.Database.Error == nil || len(report.Agents) != 3 {
		t.Fatal("corrupt database prevented agent detection")
	}
}
