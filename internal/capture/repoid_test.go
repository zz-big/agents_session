package capture_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"asx/internal/capture"
	"asx/internal/config"
	"asx/internal/memstore"
	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/testkit"
)

// repoProvider records a raw Repo for source "a" and none for "b"; both carry
// a wrong RepoID that capture must replace.
type repoProvider struct{ *testkit.Provider }

func (p repoProvider) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	res, err := p.Provider.Parse(ctx, ref, cur, lim)
	wrong := "provider/guess"
	for i := range res.Batch.Sessions {
		s := &res.Batch.Sessions[i]
		s.RepoID = &wrong
		if s.Key.NativeID == "a" {
			raw := "git@example.com:Team/Project.git"
			s.Repo = &raw
		}
	}
	return res, err
}

func TestRepoIDIsDerivedFromRepoBeforeWrite(t *testing.T) {
	home := t.TempDir()
	p := repoProvider{testkit.NewProvider(home)}
	write(t, filepath.Join(p.Root(), "a.log"), "first\n")
	write(t, filepath.Join(p.Root(), "b.log"), "first\n")
	st := memstore.New()
	e := capture.New(config.Config{ReconcileInterval: time.Hour}, []provider.Provider{p}, st, testkit.NewWatcher())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	wait(t, func() bool { return e.Status().State == capture.StateIdle && e.Status().LastReconcile != nil })
	cancel()
	testkit.Recv(t, done, deadline)

	a, err := st.GetSession(context.Background(), model.SessionKey{Agent: testkit.Agent, NativeID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Session.RepoID == nil || *a.Session.RepoID != "example.com/team/project" {
		t.Fatalf("a: RepoID = %v, want the canonical identifier of Repo", a.Session.RepoID)
	}
	b, err := st.GetSession(context.Background(), model.SessionKey{Agent: testkit.Agent, NativeID: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if b.Session.RepoID != nil {
		t.Fatalf("b: RepoID = %q, want nil without Repo", *b.Session.RepoID)
	}
}
