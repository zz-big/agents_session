package all

import (
	"context"
	"os"
	"path/filepath"
	"testing"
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
