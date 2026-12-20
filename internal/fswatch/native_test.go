//go:build windows || linux

package fswatch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatchReportsNestedChangesInNewFoldersAndStops(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	events, err := New().Watch(ctx, []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	await := func(path string) {
		t.Helper()
		for {
			select {
			case event, ok := <-events:
				if !ok {
					t.Fatalf("watch closed before %s", path)
				}
				if event.Path == path {
					return
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	file := filepath.Join(nested, "session.jsonl")
	if err := os.WriteFile(file, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	await(file)
	later := filepath.Join(dir, "later", "day")
	if err := os.MkdirAll(later, 0o700); err != nil {
		t.Fatal(err)
	}
	created := filepath.Join(later, "session.jsonl")
	if err := os.WriteFile(created, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	await(created)
	cancel()
	for range events {
	}
}
