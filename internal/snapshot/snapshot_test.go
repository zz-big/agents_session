package snapshot

import (
	"context"

	"os"
	"path/filepath"
	"testing"
	"time"
)

func sources(t *testing.T) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	db, wal := filepath.Join(dir, "agent.db"), filepath.Join(dir, "agent.db-wal")
	write(t, db, "main")
	write(t, wal, "log")
	return dir, []string{db, wal}
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAcquireNeverWritesTheSources(t *testing.T) {
	dir, src := sources(t)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, path := range src {
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o400); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	s := New(t.TempDir())
	defer s.Close()
	_, release, err := s.Acquire(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	release()
	for _, path := range src {
		info, err := os.Stat(path)
		if err != nil || !info.ModTime().Equal(at) || info.Mode().Perm() != 0o400 {
			t.Fatalf("%s changed: %v %v", path, info, err)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != len(src) {
		t.Fatalf("source directory gained files: %v", entries)
	}
}
