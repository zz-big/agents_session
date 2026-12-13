package claudecode_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/claudecode"
	"asx/internal/provider/providertest"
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

func TestBatchEndsWithTheFinalStateOfEachTurn(t *testing.T) {
	home := t.TempDir()
	write(t, home, map[string]string{mainPath: providertest.Fixture(t, "main")})
	p := claudecode.New(home)
	inv, err := p.Inventory(context.Background())
	if err != nil || len(inv.Units) != 1 {
		t.Fatalf("sources %+v %v", inv, err)
	}
	res, err := p.Parse(context.Background(), inv.Units[0].Ref, nil, provider.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Batch.Sessions) != 1 || res.Batch.Sessions[0].Key.NativeID != "session-main" {
		t.Fatalf("sessions %+v", res.Batch.Sessions)
	}
	last := map[int]model.TurnEnd{}
	for _, turn := range res.Batch.Turns {
		last[turn.Seq] = turn.End
	}
	if len(last) != 4 || last[3] != model.TurnCompleted {
		t.Fatalf("turns %+v", res.Batch.Turns)
	}
}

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
