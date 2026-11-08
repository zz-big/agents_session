package claudecode_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"asx/internal/provider"
	"asx/internal/provider/claudecode"
)

func write(t *testing.T, home string, files map[string]string) {
	t.Helper()
	for name, data := range files {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A batch replaces stored records by key, so one batch carries each session
// and each turn once, in its final state, however many records touched it.
func TestBatchCarriesFinalStateOnce(t *testing.T) {
	home := t.TempDir()
	write(t, home, map[string]string{mainPath: fixture(t, "main")})
	p := claudecode.New(home)
	refs, err := p.Discover(context.Background())
	if err != nil || len(refs) != 1 {
		t.Fatalf("sources %+v %v", refs, err)
	}
	res, err := p.Parse(context.Background(), refs[0], nil, provider.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Batch.Sessions) != 1 || res.Batch.Sessions[0].Key.NativeID != "session-main" {
		t.Fatalf("sessions %+v", res.Batch.Sessions)
	}
	seen := map[int]bool{}
	for _, turn := range res.Batch.Turns {
		if seen[turn.Seq] {
			t.Fatalf("turn %d emitted twice", turn.Seq)
		}
		seen[turn.Seq] = true
	}
	if len(seen) != 4 || res.Batch.Turns[len(res.Batch.Turns)-1].End != "completed" {
		t.Fatalf("turns %+v", res.Batch.Turns)
	}
}

// Detect reads only the first lines of each transcript; a file without a
// version there does not get read to its end.
func TestDetectReadsOnlyLeadingLines(t *testing.T) {
	home := t.TempDir()
	late := strings.Repeat(`{"type":"progress"}`+"\n", 64) + `{"type":"user","version":"0.0.1"}` + "\n"
	write(t, home, map[string]string{
		".claude/projects/example/a.jsonl": late,
		".claude/projects/example/b.jsonl": `{"type":"user","version":"9.9.9"}` + "\n",
	})
	d, err := claudecode.New(home).Detect(context.Background())
	if err != nil || d.Version == nil || *d.Version != "9.9.9" {
		t.Fatalf("detection %+v %v", d, err)
	}
}
