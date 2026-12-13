package codex_test

import (
	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/codex"
	"context"
	"github.com/klauspost/compress/zstd"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectMetadataCompressionAndOwnHeader(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".codex/sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const own = "00000000-0000-0000-0000-000000000002"
	data := []byte("{\"type\":\"session_meta\",\"payload\":{\"id\":\"parent\",\"cwd\":\"/work/parent\"}}\n{\"type\":\"session_meta\",\"payload\":{\"id\":\"" + own + "\",\"cwd\":\"/work/child\"}}\n")
	encoder, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer encoder.Close()
	for _, compressed := range []bool{false, true} {
		path := filepath.Join(dir, "rollout-"+own+".jsonl")
		content := data
		if compressed {
			path += ".zst"
			content = encoder.EncodeAll(data, nil)
		}
		if err := os.WriteFile(path, content, 0400); err != nil {
			t.Fatal(err)
		}
		p := codex.New(home)
		ref := model.SourceRef{Agent: codex.Agent, Path: path}
		description, err := p.DescribeProject(context.Background(), ref)
		if err != nil || description.Cwd != "/work/child" || description.Session.NativeID != own || description.Kind != provider.ProjectSession {
			t.Fatalf("metadata: %+v %v", description, err)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(content) {
			t.Fatal("probe modified source")
		}
	}
}
