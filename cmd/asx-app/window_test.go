package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowSizeDefaultsWhenNothingIsSaved(t *testing.T) {
	size, err := readWindowSize(filepath.Join(t.TempDir(), windowFile))
	if err != nil || size != defaultWindowSize {
		t.Fatalf("got %v, %v", size, err)
	}
}

func TestWindowSizeRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", windowFile)
	if err := writeWindowSize(path, windowSize{Width: 1500, Height: 940}); err != nil {
		t.Fatal(err)
	}
	size, err := readWindowSize(path)
	if err != nil || size != (windowSize{Width: 1500, Height: 940}) {
		t.Fatalf("got %v, %v", size, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("data dir holds %v, %v", entries, err)
	}
}

func TestWindowSizeReportsUnreadableOrTooSmallFiles(t *testing.T) {
	for name, content := range map[string]string{"corrupt": "{", "too small": `{"width":300,"height":200}`} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), windowFile)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			size, err := readWindowSize(path)
			if err == nil || !strings.HasPrefix(err.Error(), "window: ") || size != defaultWindowSize {
				t.Fatalf("got %v, %v", size, err)
			}
		})
	}
}

func TestWindowSizeSaverWritesOnlyTheLastSizeOnceResizingSettles(t *testing.T) {
	var pending []func()
	cancelled := 0
	var saved []windowSize
	s := &windowSizeSaver{
		path: "unused",
		schedule: func(f func()) func() {
			pending = append(pending, f)
			return func() { cancelled++ }
		},
		save: func(_ string, size windowSize) error { saved = append(saved, size); return nil },
		fail: func(err error) { t.Fatal(err) },
	}
	s.resized(windowSize{Width: 1000, Height: 700})
	s.resized(windowSize{Width: 1100, Height: 760})
	s.resized(windowSize{Width: 100, Height: 50})
	if len(pending) != 2 || cancelled != 1 || len(saved) != 0 {
		t.Fatalf("pending %d, cancelled %d, saved %v", len(pending), cancelled, saved)
	}
	pending[1]()
	if len(saved) != 1 || saved[0] != (windowSize{Width: 1100, Height: 760}) {
		t.Fatalf("saved %v", saved)
	}
}

func TestWindowSizeSaverDropsThePendingSizeWhenTheWindowMaximises(t *testing.T) {
	type job struct {
		run       func()
		cancelled bool
	}
	var jobs []*job
	var saved []windowSize
	s := &windowSizeSaver{
		path: "unused",
		schedule: func(f func()) func() {
			j := &job{run: f}
			jobs = append(jobs, j)
			return func() { j.cancelled = true }
		},
		save: func(_ string, size windowSize) error { saved = append(saved, size); return nil },
		fail: func(err error) { t.Fatal(err) },
	}
	s.resized(windowSize{Width: 1400, Height: 900})
	s.discard()
	for _, j := range jobs {
		if !j.cancelled {
			j.run()
		}
	}
	if len(saved) != 0 {
		t.Fatalf("saved %v", saved)
	}
}
