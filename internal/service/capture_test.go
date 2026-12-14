package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"asx/internal/capture"
	"asx/internal/projects"
	"asx/internal/testkit"
)

func TestSelectingProjectsKeepsAPausedCapturePaused(t *testing.T) {
	p := testkit.NewProvider(t.TempDir())
	path := filepath.Join(p.Root(), "a.log")
	if err := os.MkdirAll(p.Root(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("first\n"), 0600); err != nil {
		t.Fatal(err)
	}
	st := testkit.NewStore(testkit.TempStore(t))
	t.Cleanup(st.Gate.Open)
	st.Gate.Close()
	e := capture.New(capture.Options{ReconcileInterval: time.Hour, Debounce: time.Millisecond}, testkit.Providers(p), st, testkit.NewWatcher())
	control := NewControl(e)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := testkit.Recv(t, done, 3*time.Second); err != nil && !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
	st.Gate.AwaitArrival(t, 3*time.Second)
	control.Pause()
	until(t, func() bool { return control.Status().State == capture.StatePaused })
	scope, err := projects.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewCapture(scope, control, func() {}).Include(context.Background(), []string{"/work/example"}); err != nil {
		t.Fatal(err)
	}
	st.Gate.Open()
	until(t, func() bool { return control.Status().PendingParses == 0 })
	if s := control.Status(); s.State != capture.StatePaused {
		t.Fatalf("state %s after selecting projects", s.State)
	}
}

func until(t *testing.T, condition func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for !condition() {
		select {
		case <-ctx.Done():
			t.Fatal("condition did not become true")
		case <-tick.C:
		}
	}
}

func TestUntilIdleReturnsTheCauseThatStoppedCapture(t *testing.T) {
	p := testkit.NewProvider(t.TempDir())
	if err := os.MkdirAll(p.Root(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Root(), "a.log"), []byte("first\n"), 0600); err != nil {
		t.Fatal(err)
	}
	st := testkit.NewStore(testkit.TempStore(t))
	cause := errors.New("disk full")
	st.SetFail(cause)
	e := capture.New(capture.Options{ReconcileInterval: time.Hour, Debounce: time.Millisecond}, testkit.Providers(p), st, testkit.NewWatcher())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	t.Cleanup(func() { cancel(); testkit.Recv(t, done, 3*time.Second) })
	scope, err := projects.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scope.Select(context.Background(), []string{"/work/example"}); err != nil {
		t.Fatal(err)
	}
	c := NewCapture(scope, NewControl(e), func() { go func() { done <- e.Run(ctx) }() })
	if _, err := c.UntilIdle(context.Background()); !errors.Is(err, cause) {
		t.Fatalf("until idle: %v", err)
	}
}
