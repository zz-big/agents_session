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
	"asx/internal/memstore"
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

func (p annotated) Stat(ctx context.Context, ref model.SourceRef) (provider.Unit, error) {
	u, err := p.Provider.Stat(ctx, ref)
	if p.isIndex(ref) {
		u.Mode = provider.Annotation
	}
	return u, err
}

func (p annotated) Inventory(ctx context.Context) (provider.Inventory, error) {
	inv, err := p.Provider.Inventory(ctx)
	for i := range inv.Units {
		if p.isIndex(inv.Units[i].Ref) {
			inv.Units[i].Mode = provider.Annotation
		}
	}
	return inv, err
}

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

type titleLog struct {
	store.Store
	mu     sync.Mutex
	titles []string
}

func (s *titleLog) Apply(ctx context.Context, st store.SourceState, b model.Batch) error {
	s.mu.Lock()
	for _, t := range b.Titles {
		s.titles = append(s.titles, t.Session.NativeID)
	}
	s.mu.Unlock()
	return s.Store.Apply(ctx, st, b)
}

func (s *titleLog) written() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.titles...)
}

type scopedRig struct {
	e      *capture.Engine
	p      *testkit.Provider
	st     store.Store
	scope  *fakeScope
	cancel context.CancelFunc
	done   chan error
}

func newScopedRig(t *testing.T, scope *fakeScope, files ...string) *scopedRig {
	t.Helper()
	return newScopedRigWith(t, scope, func(p *testkit.Provider) provider.Provider { return p }, memstore.New(), files...)
}

func newScopedRigWith(t *testing.T, scope *fakeScope, wrap func(*testkit.Provider) provider.Provider, st store.Store, files ...string) *scopedRig {
	t.Helper()
	p := testkit.NewProvider(t.TempDir())
	for _, f := range files {
		write(t, filepath.Join(p.Root(), f+".log"), "first\nsecond\n")
	}
	scope.cwd = p.Root()
	e := capture.NewScoped(capture.Options{ReconcileInterval: time.Hour}, []provider.Provider{wrap(p)}, st, testkit.NewWatcher(), scope)
	ctx, cancel := context.WithCancel(context.Background())
	r := &scopedRig{e: e, p: p, st: st, scope: scope, cancel: cancel, done: make(chan error, 1)}
	go func() { r.done <- e.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := testkit.Recv(t, r.done, deadline); err != nil && !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
	return r
}

func (r *scopedRig) idleAfter(t *testing.T, since time.Time) {
	t.Helper()
	wait(t, func() bool {
		s := r.e.Status()
		return s.State == capture.StateIdle && s.PendingParses == 0 && s.LastReconcile != nil && !s.LastReconcile.Before(since)
	})
}

func (r *scopedRig) ref(name string) model.SourceRef {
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

func TestNewScopedRequiresScope(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewScoped without a scope must panic, never capture unrestricted")
		}
	}()
	capture.NewScoped(capture.Options{}, nil, memstore.New(), testkit.NewWatcher(), nil)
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
	if n := r.p.Parses(r.ref("b")); n != 0 {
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
	if _, ok, err := r.st.SourceState(context.Background(), r.ref("a")); err != nil || ok {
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

func TestBatchOfAnotherSessionThanTheGrantIsABrokenSourceError(t *testing.T) {
	scope := newFakeScope("a")
	scope.conflict["a"] = true
	r := newScopedRig(t, scope, "a")
	r.idleAfter(t, time.Time{})
	if r.captured(t, "a") {
		t.Fatal("conflicting batch was committed")
	}
	errs := r.sourceErrors(t)
	if len(errs) != 1 || errs[0].Ref != r.ref("a") || !strings.Contains(errs[0].Error, capture.ErrConflict.Error()) {
		t.Fatalf("source errors: %+v", errs)
	}
}

func TestAnnotationTitlesAreFilteredByTheGrantAndRereadWhenTheGenerationChanges(t *testing.T) {
	scope := newFakeScope("a", "index")
	scope.covered["a"] = true
	log := &titleLog{Store: memstore.New()}
	r := newScopedRigWith(t, scope, func(p *testkit.Provider) provider.Provider { return annotated{p} }, log, "a", "index")
	r.idleAfter(t, time.Time{})
	if got := log.written(); len(got) != 1 || got[0] != "a" {
		t.Fatalf("titles written %v, want only the covered session a", got)
	}
	if errs := r.sourceErrors(t); len(errs) != 0 {
		t.Fatalf("source errors: %+v", errs)
	}
	since := time.Now()
	r.e.ReconcileNow()
	r.idleAfter(t, since)
	if n := r.p.Parses(r.ref("index")); n != 1 {
		t.Fatalf("unchanged index parsed %d times without a generation change", n)
	}
	scope.mu.Lock()
	scope.generation++
	scope.covered["b"] = true
	scope.mu.Unlock()
	since = time.Now()
	r.e.ReconcileNow()
	r.idleAfter(t, since)
	if n := r.p.Parses(r.ref("index")); n != 2 {
		t.Fatalf("index parsed %d times, want a reread after the generation changed", n)
	}
	if got := log.written(); len(got) != 3 || got[1] != "a" || got[2] != "b" {
		t.Fatalf("titles written %v, want a then a and b", got)
	}
}

func TestStillAdmittedSourceCommitsAcrossAGenerationChange(t *testing.T) {
	scope := newFakeScope("a")
	r := newScopedRig(t, scope)
	r.idleAfter(t, time.Time{})
	r.p.Gate.Close()
	write(t, filepath.Join(r.p.Root(), "a.log"), "first\n")
	r.e.ReconcileNow()
	r.p.Gate.AwaitArrival(t, deadline)
	scope.mu.Lock()
	scope.generation++
	scope.mu.Unlock()
	r.p.Gate.Open()
	since := time.Now()
	r.e.ReconcileNow()
	r.idleAfter(t, since)
	if !r.captured(t, "a") {
		t.Fatal("a scope change that kept the source admitted discarded its batch")
	}
}
