package projects_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
	"asx/internal/testkit"
)

type described struct{ *testkit.Provider }

func (p described) DescribeProject(_ context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	name := filepath.Base(ref.Path)
	if name == "index.log" {
		return provider.SourceProject{Kind: provider.ProjectMetadata}, nil
	}
	cwd := "/work/a"
	if name == "b.log" {
		cwd = "/work/b"
	}
	if name == "child.log" {
		cwd = "/work/a/child"
	}
	return provider.SourceProject{Kind: provider.ProjectSession, Session: model.SessionKey{Agent: testkit.Agent, NativeID: name[:len(name)-4]}, Cwd: cwd}, nil
}
func setup(t *testing.T) (*projects.Manager, described, string, map[string]model.SourceRef) {
	t.Helper()
	home, dir := t.TempDir(), t.TempDir()
	p := described{testkit.NewProvider(home)}
	if err := os.MkdirAll(p.Root(), 0700); err != nil {
		t.Fatal(err)
	}
	refs := make(map[string]model.SourceRef)
	for _, name := range []string{"a", "b", "child", "index"} {
		path := filepath.Join(p.Root(), name+".log")
		if err := os.WriteFile(path, []byte("prompt\n"), 0600); err != nil {
			t.Fatal(err)
		}
		refs[name] = model.SourceRef{Agent: testkit.Agent, Path: path}
	}
	m, err := projects.New(dir, []provider.Provider{p})
	if err != nil {
		t.Fatal(err)
	}
	return m, p, dir, refs
}
func selectPaths(t *testing.T, m *projects.Manager, paths ...string) {
	t.Helper()
	if _, err := m.Select(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
}
func TestDiscoveryDoesNotParseOrAuthorize(t *testing.T) {
	m, p, dir, refs := setup(t)
	snapshot, err := m.Refresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Projects) != 0 || len(snapshot.Selected) != 0 {
		t.Fatalf("snapshot: %+v", snapshot)
	}
	for _, ref := range refs {
		if p.Parses(ref) != 0 {
			t.Fatal("discovery parsed content")
		}
		if _, err := m.Admit(context.Background(), p, ref); !errors.Is(err, projects.ErrExcluded) {
			t.Fatalf("unselected admitted: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, projects.SettingsFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("discovery persisted settings")
	}
}
func TestSelectionCoversSubdirectoriesPersistsAndClears(t *testing.T) {
	m, p, dir, refs := setup(t)
	selectPaths(t, m, "/work/a/.", "/work/a")
	for _, name := range []string{"a", "child"} {
		if _, err := m.Admit(context.Background(), p, refs[name]); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := m.Admit(context.Background(), p, refs["b"]); !errors.Is(err, projects.ErrExcluded) {
		t.Fatal("foreign project admitted")
	}
	if _, err := m.Admit(context.Background(), p, model.SourceRef{Agent: testkit.Agent, Path: filepath.Join(p.Root(), "ab.log")}); !errors.Is(err, projects.ErrExcluded) {
		t.Fatal("missing source admitted")
	}
	if got := m.Snapshot().Projects; len(got) != 1 || got[0].Cwd != "/work/a" || !got[0].Available {
		t.Fatalf("selected projects: %+v", got)
	}
	if m.Owner("/work/a/child/deep") != "/work/a" || m.Owner("/work/ab") != "" || m.Owner("/work") != "" {
		t.Fatal("owner is not the covering selected folder")
	}
	restarted, err := projects.New(dir, []provider.Provider{p})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(restarted.Snapshot().Selected, []string{"/work/a"}) {
		t.Fatal("selection not restored")
	}
	selectPaths(t, restarted)
	if _, err := restarted.Admit(context.Background(), p, refs["a"]); !errors.Is(err, projects.ErrExcluded) {
		t.Fatal("clear did not exclude")
	}
}
func TestSaveFailureAndCorruptionNeverExpandAuthorization(t *testing.T) {
	m, p, dir, refs := setup(t)
	selectPaths(t, m, "/work/a")
	path := filepath.Join(dir, projects.SettingsFile)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Select(context.Background(), []string{"/work/b"}); err == nil {
		t.Fatal("save should fail")
	}
	if _, err := m.Admit(context.Background(), p, refs["a"]); err != nil {
		t.Fatal("failure changed old selection")
	}
	if _, err := m.Admit(context.Background(), p, refs["b"]); !errors.Is(err, projects.ErrExcluded) {
		t.Fatal("failed selection granted access")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"bad", "null", "{}", "{\"projects\":null}", "{\"projects\":[\"relative\"]}", "{\"projects\":[]} trailing"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := projects.New(dir, []provider.Provider{p}); err == nil {
			t.Fatalf("accepted corrupt settings: %s", data)
		}
	}
}
func TestSelectionCommitFenceAndStaleLease(t *testing.T) {
	m, p, _, refs := setup(t)
	selectPaths(t, m, "/work/a")
	lease, err := m.Admit(context.Background(), p, refs["a"])
	if err != nil {
		t.Fatal(err)
	}
	entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() { finished <- m.Write(lease, func() error { close(entered); <-release; return nil }) }()
	<-entered
	changing := make(chan error, 1)
	go func() { _, err := m.Select(context.Background(), []string{"/work/b"}); changing <- err }()
	select {
	case err := <-changing:
		t.Fatalf("selection crossed active commit: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if err := <-changing; err != nil {
		t.Fatal(err)
	}
	if err := m.Write(lease, func() error { t.Fatal("stale write invoked"); return nil }); !errors.Is(err, projects.ErrExcluded) {
		t.Fatalf("stale write: %v", err)
	}
	if _, err := m.Parse(context.Background(), lease, p, nil, provider.Limits{}); !errors.Is(err, projects.ErrExcluded) {
		t.Fatal("stale parse invoked")
	}
	if p.Parses(refs["a"]) != 0 {
		t.Fatal("stale lease parsed")
	}
}
func TestSharedTitlesOnlySelectedSessionsAndOwnershipConflict(t *testing.T) {
	m, p, _, refs := setup(t)
	selectPaths(t, m, "/work/a")
	lease, err := m.Admit(context.Background(), p, refs["index"])
	if err != nil {
		t.Fatal(err)
	}
	a, b := model.SessionKey{Agent: testkit.Agent, NativeID: "a"}, model.SessionKey{Agent: testkit.Agent, NativeID: "b"}
	batch := model.Batch{Titles: []model.SessionTitle{{Session: a, Title: "a"}, {Session: b, Title: "b"}}, Items: []model.Item{{Session: b}}}
	if err := m.Apply(lease, batch, func(filtered model.Batch) error {
		if len(filtered.Titles) != 1 || filtered.Titles[0].Session != a || len(filtered.Items) != 0 {
			t.Fatal("shared metadata leaked")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(lease, model.Batch{Diagnostics: []model.Diagnostic{{Source: refs["b"]}}}, func(model.Batch) error { t.Fatal("foreign diagnostic committed"); return nil }); !errors.Is(err, projects.ErrConflict) {
		t.Fatalf("shared diagnostic: %v", err)
	}
	own, _ := m.Admit(context.Background(), p, refs["a"])
	cwd := "/work/b"
	if err := m.Apply(own, model.Batch{Sessions: []model.Session{{Key: a, Cwd: &cwd}}}, func(model.Batch) error { t.Fatal("conflicting batch committed"); return nil }); !errors.Is(err, projects.ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if err := m.Apply(own, model.Batch{Attachments: []model.Attachment{{Session: b}}}, func(model.Batch) error { t.Fatal("foreign attachment committed"); return nil }); !errors.Is(err, projects.ErrConflict) {
		t.Fatalf("foreign attachment: %v", err)
	}
}
func TestFolderWithoutSessionsAndCancellation(t *testing.T) {
	m, _, _, _ := setup(t)
	snapshot, err := m.Select(context.Background(), []string{"/work/new"})
	if err != nil || len(snapshot.Projects) != 1 || snapshot.Projects[0].Available {
		t.Fatalf("folder without sessions: %+v %v", snapshot, err)
	}
	if _, err := m.Select(context.Background(), []string{"relative"}); err == nil {
		t.Fatal("relative folder selected")
	}
	selectPaths(t, m)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.Select(ctx, []string{"/work/a"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	if len(m.Snapshot().Selected) != 0 {
		t.Fatal("cancel changed authorization")
	}
}
