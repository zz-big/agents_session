package claudecode_test

import (
	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/claudecode"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMissingChildCwdReturnsExplicitParentIdentity(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude/projects/encoded/main/subagents/agent-worker.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{\"sessionId\":\"main\",\"isSidechain\":true}\n"), 0400); err != nil {
		t.Fatal(err)
	}
	p := claudecode.New(home)
	description, err := p.Identify(context.Background(), model.SourceRef{Agent: claudecode.Agent, Path: path})
	if err != nil || description.ParentID != "main" || description.Session.NativeID != "main/agent-worker" || description.Cwd != "" {
		t.Fatalf("ownership: %+v %v", description, err)
	}
}

func TestProjectProbeIgnoresOpaqueAndMainFileSidechainMetadata(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude/projects/encoded/main.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data := "{\"type\":\"queue-operation\",\"cwd\":\"/work/wrong\"}\n{\"type\":\"user\",\"isSidechain\":true,\"cwd\":\"/work/sidechain\"}\n{\"type\":\"user\",\"cwd\":\"/work/main\"}\n"
	if err := os.WriteFile(path, []byte(data), 0400); err != nil {
		t.Fatal(err)
	}
	p := claudecode.New(home)
	description, err := p.Identify(context.Background(), model.SourceRef{Agent: claudecode.Agent, Path: path})
	if err != nil || description.Cwd != "/work/main" {
		t.Fatalf("metadata: %+v %v", description, err)
	}
}
func TestDetectVersionDoesNotReadAnOversizedRecord(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude/projects/encoded/main.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data := "{\"content\":\"" + strings.Repeat("x", 2<<20) + "\",\"version\":\"late-version\"}\n"
	if err := os.WriteFile(path, []byte(data), 0400); err != nil {
		t.Fatal(err)
	}
	detection, err := claudecode.New(home).Detect(context.Background())
	if err != nil || !detection.Installed || detection.Version != nil {
		t.Fatalf("unbounded version detection: %+v %v", detection, err)
	}
}

func TestSessionCwdStaysAtTheProbedStartWhenTheShellMovesIntoASubdirectory(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude/projects/encoded/main.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data := `{"type":"user","uuid":"u1","cwd":"/work/main","timestamp":"2026-01-01T00:00:00Z","message":{"content":"First prompt"}}` + "\n" +
		`{"type":"user","uuid":"u2","parentUuid":"u1","cwd":"/work/main/frontend","timestamp":"2026-01-01T00:01:00Z","message":{"content":"Second prompt"}}` + "\n"
	if err := os.WriteFile(path, []byte(data), 0400); err != nil {
		t.Fatal(err)
	}
	p := claudecode.New(home)
	ref := model.SourceRef{Agent: claudecode.Agent, Path: path}
	description, err := p.Identify(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Parse(context.Background(), ref, nil, provider.Limits{})
	if err != nil || len(res.Batch.Sessions) != 1 || res.Batch.Turns[len(res.Batch.Turns)-1].Seq != 1 {
		t.Fatalf("parse: %+v %v", res.Batch, err)
	}
	if cwd := res.Batch.Sessions[0].Cwd; cwd == nil || *cwd != description.Cwd || description.Cwd != "/work/main" {
		t.Fatalf("session cwd %v, probed %q", cwd, description.Cwd)
	}
}
