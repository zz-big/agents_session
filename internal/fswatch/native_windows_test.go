package fswatch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatchReportsNestedChangesAndStops(t *testing.T) {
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
	file := filepath.Join(nested, "session.jsonl")
	if err := os.WriteFile(file, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("watch closed before change")
			}
			if event.Path == file {
				cancel()
				for range events {
				}
				return
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
