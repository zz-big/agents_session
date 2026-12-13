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

// fakeScope implements capture.Scope by source name ("a" for a.log). Its
// leases are zero values, so they describe session sources, never shared
// metadata; shared replay stays covered by projects and app tests.
type fakeScope struct {
	mu            sync.Mutex
	allowed       map[string]bool
	revoked       map[string]bool // a lease for this source is stale
	revokeOnApply map[string]bool // the next Apply finds the lease stale
	conflict      map[string]bool
	observed      []model.SourceRef
	leases        map[*projects.Lease]model.SourceRef
}

func newFakeScope(allowed ...string) *fakeScope {
	f := &fakeScope{allowed: map[string]bool{}, revoked: map[string]bool{}, revokeOnApply: map[string]bool{}, conflict: map[string]bool{}, leases: map[*projects.Lease]model.SourceRef{}}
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

// stale reports whether work under l must be dropped.
func (f *fakeScope) stale(l *projects.Lease) (model.SourceRef, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ref, ok := f.leases[l]
	return ref, !ok || f.revoked[name(ref)]
}

func (f *fakeScope) Observe(_ context.Context, _ provider.Provider, refs []model.SourceRef) error {
	f.mu.Lock()
	f.observed = append(f.observed, refs...)
	f.mu.Unlock()
	return nil
}

func (f *fakeScope) Admit(_ context.Context, _ provider.Provider, ref model.SourceRef) (*projects.Lease, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.allowed[name(ref)] {
		return nil, projects.ErrExcluded
	}
	l := &projects.Lease{}
	f.leases[l] = ref
	return l, nil
}

func (f *fakeScope) Parse(ctx context.Context, l *projects.Lease, p provider.Provider, cursor model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	ref, stale := f.stale(l)
	if stale {
		return provider.ParseResult{}, projects.ErrExcluded
	}
	return p.Parse(ctx, ref, cursor, lim)
}

func (f *fakeScope) Write(l *projects.Lease, write func() error) error {
	if _, stale := f.stale(l); stale {
		return projects.ErrExcluded
	}
	return write()
}

func (f *fakeScope) Apply(l *projects.Lease, b model.Batch, write func(model.Batch) error) error {
	ref, stale := f.stale(l)
	f.mu.Lock()
	if f.revokeOnApply[name(ref)] {
		f.revokeOnApply[name(ref)] = false
		f.revoked[name(ref)] = true
		stale = true
	}
	conflict := f.conflict[name(ref)]
	f.mu.Unlock()
	if stale {
		return projects.ErrExcluded
	}
	if conflict {
		return projects.ErrConflict
	}
	return write(b)
}

type scopedRig struct {
	e      *capture.Engine
	p      *testkit.Provider
	st     *memstore.Store
	scope  *fakeScope
	cancel context.CancelFunc
	done   chan error
}

func newScopedRig(t *testing.T, scope *fakeScope, files ...string) *scopedRig {
	t.Helper()
	p := testkit.NewProvider(t.TempDir())
	for _, f := range files {
		write(t, filepath.Join(p.Root(), f+".log"), "first\nsecond\n")
	}
	st := memstore.New()
	e := capture.NewScoped(capture.Options{ReconcileInterval: time.Hour}, []provider.Provider{p}, st, testkit.NewWatcher(), scope)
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

// idleAfter waits for a reconcile that finished after since.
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

// An excluded source is observed but never parsed, stored or marked failed.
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

// A lease that goes stale at commit drops the batch: no rows, no cursor, no
// error. Once admitted again, the next reconcile captures from the start.
func TestScopedCaptureDropsBatchOfStaleLease(t *testing.T) {
	scope := newFakeScope("a")
	scope.revokeOnApply["a"] = true
	r := newScopedRig(t, scope, "a")
	r.idleAfter(t, time.Time{})
	if r.captured(t, "a") {
		t.Fatal("batch committed under a stale lease")
	}
	if _, ok, err := r.st.SourceState(context.Background(), r.ref("a")); err != nil || ok {
		t.Fatalf("stale lease advanced source state: ok=%v err=%v", ok, err)
	}
	if errs := r.sourceErrors(t); len(errs) != 0 {
		t.Fatalf("stale lease recorded errors: %+v", errs)
	}

	scope.set(scope.revoked, "a", false)
	since := time.Now()
	r.e.ReconcileNow()
	r.idleAfter(t, since)
	if !r.captured(t, "a") {
		t.Fatal("source was not captured after it was admitted again")
	}
}

// Ambiguous ownership is a source error, retried later, and writes nothing.
func TestScopedConflictIsSourceError(t *testing.T) {
	scope := newFakeScope("a")
	scope.conflict["a"] = true
	r := newScopedRig(t, scope, "a")
	r.idleAfter(t, time.Time{})
	if r.captured(t, "a") {
		t.Fatal("conflicting batch was committed")
	}
	errs := r.sourceErrors(t)
	if len(errs) != 1 || errs[0].Ref != r.ref("a") || !strings.Contains(errs[0].Error, projects.ErrConflict.Error()) {
		t.Fatalf("source errors: %+v", errs)
	}
}
