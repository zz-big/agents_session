package main

import (
	"bytes"
	"database/sql"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestSchemaMismatchIsReadOnlyAndDoctorFinding(t *testing.T) {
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
	for _, args := range [][]string{{"list"}, {"search", "prompt"}, {"show", "codex", "missing"}, {"stats"}, {"export", "codex", "missing"}, {"status"}} {
		code, out, stderr := invoke(t, d, args...)
		if code != 1 || len(out) != 0 || !strings.Contains(stderr, "rebuild") {
			t.Fatalf("mismatch %v: %d %s", args, code, stderr)
		}
	}
	report := decode[doctorView](t, successful(t, d, "doctor", "--json"))
	if report.Database.Readable || report.Database.Error == nil || !strings.Contains(*report.Database.Error, "rebuild") {
		t.Fatal("doctor failed to report incompatible schema")
	}
	if !reflect.DeepEqual(before, directoryState(t, cfg.DataDir)) {
		t.Fatal("schema check changed database")
	}
}
func TestCorruptDatabaseDoctorContinuesDetection(t *testing.T) {
	cfg := settings(t)
	if err := os.WriteFile(cfg.DBPath, bytes.Repeat([]byte("invalid"), 100), 0600); err != nil {
		t.Fatal(err)
	}
	report := decode[doctorView](t, successful(t, depsFor(cfg), "doctor", "--json"))
	if report.Database.Readable || report.Database.Error == nil || len(report.Agents) != 2 {
		t.Fatal("corrupt database prevented agent detection")
	}
}
