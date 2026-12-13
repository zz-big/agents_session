package all

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

func TestCensusCountsRecordKindsPerAgentWithoutTheIndex(t *testing.T) {
	home := t.TempDir()
	files := map[string]string{
		".codex/sessions/2026/01/01/rollout-a.jsonl": `{"type":"session_meta","payload":{"id":"a"}}` + "\n" + `{"type":"event_msg","payload":{"type":"future_event"}}` + "\n" + `{"type":"future_record"}` + "\n" + "not json\n",
		".codex/session_index.jsonl":                 `{"id":"a","thread_name":"t"}` + "\n",
		".claude/projects/example/s.jsonl":           `{"type":"user","uuid":"u"}` + "\n" + `{"type":"future-metadata"}` + "\n",
	}
	for rel, content := range files {
		path := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Census(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	cx, cl := got["codex"], got["claudecode"]
	if cx == nil || cx.Sources != 1 || cx.Lines != 4 || cx.Undecodable != 1 || cx.Handled["session_meta"] != 1 ||
		cx.Ignored["event_msg/future_event"] != 1 || cx.Unknown["future_record"] != 1 {
		t.Fatalf("codex census %+v", cx)
	}
	if cl == nil || cl.Sources != 1 || cl.Handled["user"] != 1 || cl.Unknown["future-metadata"] != 1 {
		t.Fatalf("claudecode census %+v", cl)
	}
}

type kindPanics struct {
	exploding
	path string
}

func (k kindPanics) Detect(context.Context) (provider.Detection, error) {
	return provider.Detection{Installed: true}, nil
}

func (k kindPanics) Inventory(context.Context) (provider.Inventory, error) {
	return provider.Inventory{Units: []provider.Unit{{Ref: model.SourceRef{Agent: "boom", Path: k.path}, Mode: provider.Incremental}}}, nil
}

func (k kindPanics) Catalogs() []linefile.Catalog { return nil }

func (k kindPanics) CatalogFor(model.SourceRef) (linefile.Catalog, linefile.Decoder, bool) {
	return linefile.Catalog{Kind: func([]byte) (string, bool) { panic("kind") }}, nil, true
}

func TestCensusTurnsAProviderPanicIntoABrokenErrorNamingTheAgent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.jsonl")
	if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := census(context.Background(), []provider.Provider{guard(kindPanics{path: path})})
	if !errors.Is(err, provider.ErrBroken) || !strings.Contains(err.Error(), "boom: Census panicked") {
		t.Fatalf("error %v", err)
	}
}
