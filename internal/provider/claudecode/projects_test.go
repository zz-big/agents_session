package claudecode_test

import (
	"asx/internal/model"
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
	description, err := p.DescribeProject(context.Background(), model.SourceRef{Agent: claudecode.Agent, Path: path})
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
	description, err := p.DescribeProject(context.Background(), model.SourceRef{Agent: claudecode.Agent, Path: path})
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
