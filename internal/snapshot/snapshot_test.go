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
	before := make(map[string]os.FileMode)
	for _, path := range src {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		before[path] = info.Mode().Perm()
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
		if err != nil || !info.ModTime().Equal(at) || info.Mode().Perm() != before[path] {
			t.Fatalf("%s changed: %v %v", path, info, err)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != len(src) {
		t.Fatalf("source directory gained files: %v", entries)
	}
}

func TestOnlyCopiesNoProcessHoldsAreRemoved(t *testing.T) {
	_, src := sources(t)
	root := t.TempDir()
	acquire := func() (*Store, string) {
		t.Helper()
		s := New(root)
		files, release, err := s.Acquire(context.Background(), src)
		if err != nil {
			t.Fatal(err)
		}
		release()
		return s, files[0]
	}
	exists := func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	}
	crashed, left := acquire()
	running, held := acquire()
	defer running.Close()
	if !exists(left) {
		t.Fatal("copies of a running process were removed")
	}
	if err := crashed.owned.Close(); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(root, "unrelated")
	if err := os.Mkdir(unrelated, 0o700); err != nil {
		t.Fatal(err)
	}
	next, _ := acquire()
	defer next.Close()
	if exists(left) || !exists(held) || !exists(unrelated) {
		t.Fatalf("left %v, held %v, unrelated %v; want only the first gone", exists(left), exists(held), exists(unrelated))
	}
}
