package capture_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"asx/internal/capture"
	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
	"asx/internal/store"
	"asx/internal/testkit"
)

type fakeScope struct {
	mu             sync.Mutex
	cwd            string
	allowed        map[string]bool
	revoked        map[string]bool
	revokeOnCommit map[string]bool
	conflict       map[string]bool
	covered        map[string]bool
	observed       []model.SourceRef
	generation     uint64
}

func newFakeScope(allowed ...string) *fakeScope {
	f := &fakeScope{allowed: map[string]bool{}, revoked: map[string]bool{}, revokeOnCommit: map[string]bool{}, conflict: map[string]bool{}, covered: map[string]bool{}, generation: 1}
	for _, name := range allowed {
		f.allowed[name] = true
	}
	return f
}

func name(ref model.SourceRef) string { return strings.TrimSuffix(filepath.Base(ref.Path), ".log") }

func (f *fakeScope) set(m map[string]bool, key string, v bool) {
	f.mu.Lock()
	m[key] = v
	f.mu.Unlock()
}

func (f *fakeScope) Observe(_ context.Context, _ provider.Provider, units []provider.Unit) error {
	f.mu.Lock()
	for _, u := range units {
		f.observed = append(f.observed, u.Ref)
	}
	f.mu.Unlock()
	return nil
}

func (f *fakeScope) Admit(_ context.Context, _ provider.Provider, u provider.Unit) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.allowed[name(u.Ref)] || f.revoked[name(u.Ref)] {
		return projects.ErrExcluded
	}
	return nil
}

func (f *fakeScope) Commit(ref model.SourceRef, write func(projects.Grant) error) error {
	n := name(ref)
	f.mu.Lock()
	if f.revokeOnCommit[n] {
		f.revokeOnCommit[n] = false
		f.revoked[n] = true
	}
	excluded := !f.allowed[n] || f.revoked[n]
	owner := n
	if f.conflict[n] {
		owner = "someone-else"
	}
	covered := make(map[string]bool, len(f.covered))
	for k, v := range f.covered {
		covered[k] = v
	}
	grant := projects.Grant{
		Project: provider.SourceProject{Session: model.SessionKey{Agent: testkit.Agent, NativeID: owner}, Cwd: f.cwd},
		Covers:  func(k model.SessionKey) bool { return covered[k.NativeID] },
	}
	f.mu.Unlock()
	if excluded {
		return projects.ErrExcluded
	}
	return write(grant)
}

func (f *fakeScope) Generation() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.generation
}

type annotated struct{ *testkit.Provider }

func (p annotated) isIndex(ref model.SourceRef) bool { return name(ref) == "index" }

func (p annotated) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	res, err := p.Provider.Parse(ctx, ref, cur, lim)
	if err != nil || !p.isIndex(ref) {
		return res, err
	}
	var titles []model.SessionTitle
	for _, id := range []string{"a", "b"} {
		titles = append(titles, model.SessionTitle{Session: model.SessionKey{Agent: testkit.Agent, NativeID: id}, Title: "Title " + id})
	}
	return provider.ParseResult{Batch: model.Batch{Titles: titles}}, nil
}

type scopedRig struct {
	*rig
	st    store.Store
	scope *fakeScope
}

func newScopedRig(t *testing.T, scope *fakeScope, files ...string) *scopedRig {
	t.Helper()
	return newScopedRigWith(t, scope, func(p *testkit.Provider) provider.Provider { return p }, testkit.TempStore(t), files...)
}

func newScopedRigWith(t *testing.T, scope *fakeScope, wrap func(*testkit.Provider) provider.Provider, st store.Store, files ...string) *scopedRig {
	t.Helper()
	r := newRig(t, 0)
	for _, f := range files {
		write(t, filepath.Join(r.p.Root(), f+".log"), "first\nsecond\n")
	}
	scope.cwd = r.p.Root()
	r.e = capture.NewScoped(capture.Options{ReconcileInterval: time.Hour}, []provider.Provider{wrap(r.p)}, st, r.w, scope)
	r.run()
	return &scopedRig{rig: r, st: st, scope: scope}
}

func (r *scopedRig) refOf(name string) model.SourceRef {
	return model.SourceRef{Agent: testkit.Agent, Path: filepath.Join(r.p.Root(), name+".log")}
}

func (r *scopedRig) captured(t *testing.T, name string) bool {
	t.Helper()
	_, err := r.st.GetSession(context.Background(), model.SessionKey{Agent: testkit.Agent, NativeID: name})
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	return err == nil
}

func (r *scopedRig) sourceErrors(t *testing.T) []store.SourceError {
	t.Helper()
	errs, err := r.st.SourceErrors(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	return errs
}

func TestScopedCaptureSkipsExcludedSources(t *testing.T) {
	r := newScopedRig(t, newFakeScope("a"), "a", "b")
	r.idleAfter(t, time.Time{})
	if !r.captured(t, "a") {
		t.Fatal("selected source a was not captured")
	}
	if r.captured(t, "b") {
		t.Fatal("excluded source b was captured")
	}
	if n := r.p.Parses(r.refOf("b")); n != 0 {
		t.Fatalf("excluded source b parsed %d times", n)
	}
	if errs := r.sourceErrors(t); len(errs) != 0 {
		t.Fatalf("source errors: %+v", errs)
	}
	r.scope.mu.Lock()
	observed := len(r.scope.observed)
	r.scope.mu.Unlock()
	if observed < 2 {
		t.Fatalf("observed %d sources, want both before admission", observed)
	}
}

func TestScopedCaptureDropsTheBatchOfASourceExcludedBeforeItsCommit(t *testing.T) {
	scope := newFakeScope("a")
	scope.revokeOnCommit["a"] = true
	r := newScopedRig(t, scope, "a")
	r.idleAfter(t, time.Time{})
	if r.captured(t, "a") {
		t.Fatal("batch committed after its source was excluded")
	}
	if _, ok, err := r.st.SourceState(context.Background(), r.refOf("a")); err != nil || ok {
		t.Fatalf("excluded source advanced its state: ok=%v err=%v", ok, err)
	}
	if errs := r.sourceErrors(t); len(errs) != 0 {
		t.Fatalf("excluded source recorded errors: %+v", errs)
	}

	scope.set(scope.revoked, "a", false)
	since := time.Now()
	r.e.ReconcileNow()
	r.idleAfter(t, since)
	if !r.captured(t, "a") {
		t.Fatal("source was not captured after it was admitted again")
	}
}
