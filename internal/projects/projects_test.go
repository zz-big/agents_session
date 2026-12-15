package projects_test

import (
	"context"
	"errors"

	"os"
	"path/filepath"
	"reflect"
	"slices"

	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
	"asx/internal/testkit"
)

type described struct {
	*testkit.Provider
	fail *error
}

func (p described) Identify(_ context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if *p.fail != nil {
		return provider.SourceProject{}, *p.fail
	}
	name := filepath.Base(ref.Path)
	cwd := "/work/a"
	if name == "b.log" {
		cwd = "/work/b"
	}
	if name == "child.log" {
		cwd = "/work/a/child"
	}
	return provider.SourceProject{Session: model.SessionKey{Agent: testkit.Agent, NativeID: name[:len(name)-4]}, Cwd: cwd}, nil
}

func setup(t *testing.T) (*projects.Manager, described, string, map[string]provider.Unit) {
	t.Helper()
	home, dir := t.TempDir(), t.TempDir()
	p := described{testkit.NewProvider(home), new(error)}
	p.SetMode(func(ref model.SourceRef) provider.Mode {
		if filepath.Base(ref.Path) == "index.log" {
			return provider.Annotation
		}
		return provider.Incremental
	})
	if err := os.MkdirAll(p.Root(), 0700); err != nil {
		t.Fatal(err)
	}
	units := make(map[string]provider.Unit)
	for _, name := range []string{"a", "b", "child", "index"} {
		path := filepath.Join(p.Root(), name+".log")
		if err := os.WriteFile(path, []byte("prompt\n"), 0600); err != nil {
			t.Fatal(err)
		}
		u, err := p.Stat(context.Background(), model.SourceRef{Agent: testkit.Agent, Path: path})
		if err != nil {
			t.Fatal(err)
		}
		units[name] = u
	}
	m, err := projects.New(dir, []provider.Provider{p})
	if err != nil {
		t.Fatal(err)
	}
	return m, p, dir, units
}

func commit(m *projects.Manager, u provider.Unit) (provider.SourceProject, func(model.SessionKey) bool, error) {
	var project provider.SourceProject
	var covers func(model.SessionKey) bool
	err := m.Commit(u.Ref, func(g projects.Grant) error {
		project, covers = g.Project, g.Covers
		return nil
	})
	return project, covers, err
}

func selectPaths(t *testing.T, m *projects.Manager, paths ...string) {
	t.Helper()
	if _, err := m.Select(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
}

func TestSelectionCoversSubdirectoriesPersistsAndClears(t *testing.T) {
	m, p, dir, refs := setup(t)
	selectPaths(t, m, "/work/a/.", "/work/a")
	for _, name := range []string{"a", "child"} {
		if err := m.Admit(context.Background(), p, refs[name]); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := m.Admit(context.Background(), p, refs["b"]); !errors.Is(err, projects.ErrExcluded) {
		t.Fatal("foreign project admitted")
	}
	if got := m.Snapshot().Projects; len(got) != 1 || got[0].Cwd != "/work/a" || !got[0].Available {
		t.Fatalf("selected projects: %+v", got)
	}
	owner := func(cwd string) string {
		return projects.Covering(func(path string) bool { return slices.Contains(m.Selected(), path) }, cwd)
	}
	if owner("/work/a/child/deep") != "/work/a" || owner("/work/ab") != "" || owner("/work") != "" {
		t.Fatal("owner is not the covering selected folder")
	}
	restarted, err := projects.New(dir, []provider.Provider{p})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(restarted.Selected(), []string{"/work/a"}) || !reflect.DeepEqual(restarted.Snapshot().Selected, []string{"/work/a"}) {
		t.Fatal("selection not restored")
	}
	selectPaths(t, restarted)
	if got := restarted.Selected(); got == nil || len(got) != 0 {
		t.Fatalf("cleared selection: %#v", got)
	}
	if err := restarted.Admit(context.Background(), p, refs["a"]); !errors.Is(err, projects.ErrExcluded) {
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
	if err := m.Admit(context.Background(), p, refs["a"]); err != nil {
		t.Fatal("failure changed old selection")
	}
	if err := m.Admit(context.Background(), p, refs["b"]); !errors.Is(err, projects.ErrExcluded) {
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
func TestSelectionWaitsForAnActiveCommitAndExcludesLaterCommits(t *testing.T) {
	m, p, _, refs := setup(t)
	selectPaths(t, m, "/work/a")
	if err := m.Admit(context.Background(), p, refs["a"]); err != nil {
		t.Fatal(err)
	}
	gen := m.Generation()
	entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		finished <- m.Commit(refs["a"].Ref, func(projects.Grant) error {
			close(entered)
			<-release
			return nil
		})
	}()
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
	if err := m.Commit(refs["a"].Ref, func(projects.Grant) error { t.Fatal("excluded write invoked"); return nil }); !errors.Is(err, projects.ErrExcluded) {
		t.Fatalf("commit after exclusion: %v", err)
	}
	if m.Generation() == gen {
		t.Fatal("selection change did not advance the generation")
	}
}

func TestAnnotationCommitCoversOnlySelectedSessions(t *testing.T) {
	m, p, _, refs := setup(t)
	if err := m.Admit(context.Background(), p, refs["index"]); !errors.Is(err, projects.ErrExcluded) {
		t.Fatalf("annotation admitted with nothing selected: %v", err)
	}
	if _, err := m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	selectPaths(t, m, "/work/a")
	if err := m.Admit(context.Background(), p, refs["index"]); err != nil {
		t.Fatal(err)
	}
	_, covers, err := commit(m, refs["index"])
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"a": true, "child": true, "b": false, "index": false} {
		if got := covers(model.SessionKey{Agent: testkit.Agent, NativeID: name}); got != want {
			t.Errorf("covers(%s) = %v, want %v", name, got, want)
		}
	}
	if snap := m.Snapshot(); len(snap.Issues) != 0 {
		t.Fatalf("annotation reported as an ownership issue: %+v", snap.Issues)
	}
}

func TestOnlyAReadFailureIsIdentifiedAgainWithoutAChange(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		retried bool
	}{
		{"unreadable", errors.New("temporarily unreadable"), true},
		{"unknown project", provider.ErrProjectUnknown, false},
		{"broken", provider.ErrBroken, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, p, _, units := setup(t)
			ctx := context.Background()
			*p.fail = tc.err
			selectPaths(t, m, "/work/a")
			if err := m.Admit(ctx, p, units["a"]); !errors.Is(err, projects.ErrExcluded) || errors.Is(err, projects.ErrUnidentified) != tc.retried {
				t.Fatalf("Admit while failing: %v", err)
			}
			*p.fail = nil
			if err := m.Admit(ctx, p, units["a"]); (err == nil) != tc.retried {
				t.Fatalf("Admit after the failure: %v", err)
			}
		})
	}
}
