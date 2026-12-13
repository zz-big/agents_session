package codex_test

import (
	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/codex"
	"asx/internal/provider/providertest"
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

func TestResumedRolloutProjectMatchesParsedSession(t *testing.T) {
	const original, resumed = "11111111-1111-4111-8111-111111111111", "44444444-4444-4444-8444-444444444444"
	data, err := os.ReadFile("testdata/resumed.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	name := ".codex/sessions/2026/01/04/rollout-2026-01-04T00-00-00-" + original + "_" + resumed + ".jsonl"
	c := providertest.FileCase{Name: "resumed", Files: map[string]string{name: string(data)}}
	snap := providertest.Parse(t, factory, c)
	if len(snap.Sessions) != 1 || snap.Sessions[0].Session.Key.NativeID != resumed || snap.Sessions[0].Session.Cwd == nil {
		t.Fatalf("parsed %+v", snap.Sessions)
	}
	home := t.TempDir()
	path := filepath.Join(home, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0400); err != nil {
		t.Fatal(err)
	}
	description, err := codex.New(home).DescribeProject(context.Background(), model.SourceRef{Agent: codex.Agent, Path: path})
	if err != nil || description.Session.NativeID != resumed || description.Cwd != *snap.Sessions[0].Session.Cwd || description.ParentID != "" {
		t.Fatalf("project %+v %v, want the parsed session %s in %s", description, err, resumed, *snap.Sessions[0].Session.Cwd)
	}
}
