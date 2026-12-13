package snapshot

import (
	"context"
	"errors"
	"io/fs"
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

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func touch(t *testing.T, path, data string, at time.Time) {
	t.Helper()
	write(t, path, data)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestAcquireCopiesSourcesUnderTheirNamesAndSkipsAbsentOptionalOnes(t *testing.T) {
	_, src := sources(t)
	missing := filepath.Join(filepath.Dir(src[0]), "agent.db-extra")
	s := New(filepath.Join(t.TempDir(), "snapshots"))
	defer s.Close()
	files, release, err := s.Acquire(context.Background(), []string{src[0], src[1], missing})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if filepath.Base(files[0]) != "agent.db" || filepath.Base(files[1]) != "agent.db-wal" || files[2] != "" {
		t.Fatalf("files %v", files)
	}
	if filepath.Dir(files[0]) != filepath.Dir(files[1]) || read(t, files[0]) != "main" || read(t, files[1]) != "log" {
		t.Fatalf("copy %v", files)
	}
}

func TestAcquireReusesTheCopyUntilASourceChanges(t *testing.T) {
	_, src := sources(t)
	s := New(t.TempDir())
	defer s.Close()
	first, releaseFirst, err := s.Acquire(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	again, releaseAgain, err := s.Acquire(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	releaseAgain()
	if again[0] != first[0] {
		t.Fatalf("unchanged sources copied again: %s, %s", first[0], again[0])
	}
	touch(t, src[1], "log+", time.Now().Add(time.Hour))
	next, releaseNext, err := s.Acquire(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseNext()
	if next[0] == first[0] || read(t, next[1]) != "log+" {
		t.Fatalf("changed sources not copied: %v", next)
	}
	if read(t, first[0]) != "main" {
		t.Fatal("a copy in use was removed")
	}
	releaseFirst()
	releaseFirst()
	if _, err := os.Stat(filepath.Dir(first[0])); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stale copy kept after its last release: %v", err)
	}
}

func TestAcquireWithoutTheFirstSourceIsNotExist(t *testing.T) {
	dir := t.TempDir()
	s := New(t.TempDir())
	defer s.Close()
	if _, _, err := s.Acquire(context.Background(), []string{filepath.Join(dir, "agent.db")}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error %v", err)
	}
}

func TestAcquireRetriesWhileSourcesChangeAndThenFails(t *testing.T) {
	_, src := sources(t)
	s := New(t.TempDir())
	defer s.Close()
	changes := 0
	s.afterCopy = func() {
		changes++
		touch(t, src[1], "log", time.Now().Add(time.Duration(changes)*time.Hour))
	}
	if _, _, err := s.Acquire(context.Background(), src); !errors.Is(err, ErrUnstable) {
		t.Fatalf("error %v", err)
	}
	if changes != Attempts {
		t.Fatalf("copied %d times, want %d", changes, Attempts)
	}
	s.afterCopy = func() {
		if changes < Attempts+2 {
			changes++
			touch(t, src[1], "log", time.Now().Add(time.Duration(changes)*time.Hour))
		}
	}
	files, release, err := s.Acquire(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	release()
	entries, err := os.ReadDir(filepath.Dir(filepath.Dir(files[0])))
	if err != nil || len(entries) != 1 {
		t.Fatalf("copies left behind: %v %v", entries, err)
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

func TestCloseRemovesEveryCopyAndRefusesLaterAcquires(t *testing.T) {
	_, src := sources(t)
	root := filepath.Join(t.TempDir(), "snapshots")
	s := New(root)
	if _, _, err := s.Acquire(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("left behind: %v %v", entries, err)
	}
	if _, _, err := s.Acquire(context.Background(), src); !errors.Is(err, ErrClosed) {
		t.Fatalf("error %v", err)
	}
}
