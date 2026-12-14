package capture_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"asx/internal/capture"
	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/testkit"
)

type repoProvider struct{ *testkit.Provider }

func (p repoProvider) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	res, err := p.Provider.Parse(ctx, ref, cur, lim)
	wrong := "provider/guess"
	for i := range res.Batch.Sessions {
		s := &res.Batch.Sessions[i]
		s.RepoID = &wrong
		switch s.Key.NativeID {
		case "a":
			raw := "git@example.com:Team/Project.git"
			s.Repo = &raw
		case "c":
			raw := "https://user:secret-token@example.com/team/project.git?ref=x#frag"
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
	write(t, filepath.Join(p.Root(), "c.log"), "first\n")
	st := testkit.TempStore(t)
	e := capture.New(capture.Options{ReconcileInterval: time.Hour}, []provider.Provider{p}, st, testkit.NewWatcher())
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
	c, err := st.GetSession(context.Background(), model.SessionKey{Agent: testkit.Agent, NativeID: "c"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Session.Repo == nil || *c.Session.Repo != "https://example.com/team/project.git" || c.Session.RepoID == nil || *c.Session.RepoID != "example.com/team/project" {
		t.Fatalf("c: Repo = %v RepoID = %v, want the remote without credentials, query or fragment", deref(c.Session.Repo), deref(c.Session.RepoID))
	}
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
