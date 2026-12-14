//go:build darwin && cgo

package fswatch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func awaitPath(t *testing.T, events <-chan Event, path string) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("watch closed")
			}
			if ev.Path == path {
				return
			}
		case <-deadline.C:
			t.Fatalf("no event for %s", path)
		}
	}
}
func TestWatchCreateAppendRenameAndCancel(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		events, err := New().Watch(ctx, []string{root})
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		t.Cleanup(cancel)
		path := filepath.Join(root, "sample")
		if err = os.WriteFile(path, []byte("start\n"), 0600); err != nil {
			t.Fatal(err)
		}
		awaitPath(t, events, path)
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString("append\n")
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		awaitPath(t, events, path)
		renamed := path + "-renamed"
		if err = os.Rename(path, renamed); err != nil {
			t.Fatal(err)
		}
		awaitPath(t, events, renamed)
		cancel()
		deadline := time.After(3 * time.Second)
		for events != nil {
			select {
			case _, ok := <-events:
				if !ok {
					events = nil
				}
			case <-deadline:
				t.Fatal("cancel did not close watcher")
			}
		}
		os.Remove(renamed)
	}
}
func TestOverflowDoesNotBlock(t *testing.T) {
	out := make(chan Event, 2)
	deliver(out, Event{Path: "a"})
	deliver(out, Event{Path: "b"})
	deliver(out, Event{Path: "c"})
	found := false
	for len(out) > 0 {
		found = found || (<-out).Overflow
	}
	if !found {
		t.Fatal("missing overflow")
	}
}
func TestOutsideRoot(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, err := New().Watch(ctx, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err = os.WriteFile(outside, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	timer := time.NewTimer(500 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case ev := <-events:
			if ev.Path == outside {
				t.Fatal("outside root event")
			}
		case <-timer.C:
			return
		}
	}
}

func TestNativeOverflowFlags(t *testing.T) {
	for _, flag := range []eventFlags{1, 2, 4, 8, 0x20} {
		if !needsScan(flag) {
			t.Fatalf("flag %#x must reconcile", flag)
		}
	}
	if needsScan(eventFlagItemCreated) {
		t.Fatal("normal event is overflow")
	}
}
