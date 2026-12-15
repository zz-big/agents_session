package capture_test

import (
	"context"
	"errors"

	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"asx/internal/capture"
	"asx/internal/fswatch"
	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
	"asx/internal/store/storetest"
	"asx/internal/testkit"
)

type everything struct{}

func (everything) Observe(context.Context, provider.Provider, []provider.Unit) error { return nil }
func (everything) Admit(context.Context, provider.Provider, provider.Unit) error     { return nil }
func (everything) Generation() uint64                                                { return 1 }
func (everything) Commit(_ model.SourceRef, write func(projects.Grant) error) error {
	return write(projects.Grant{Covers: func(model.SessionKey) bool { return true }})
}

const (
	deadline   = 3 * time.Second
	activePoll = 10 * time.Millisecond
)

func wait(t *testing.T, condition func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		if condition() {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("condition did not become true")
		case <-tick.C:
		}
	}
}
func write(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

type rig struct {
	e       *capture.Engine
	p       *testkit.Provider
	w       *testkit.Watcher
	s       *testkit.Store
	cancel  context.CancelFunc
	done    chan error
	ref     model.SourceRef
	ctx     context.Context
	started bool
	stopped bool
}

func newRig(t *testing.T, files int) *rig {
	t.Helper()
	home := t.TempDir()
	p := testkit.NewProvider(home)
	ref := model.SourceRef{Agent: testkit.Agent, Path: filepath.Join(p.Root(), "a.log")}
	for i := 0; i < files; i++ {
		write(t, filepath.Join(p.Root(), string(rune('a'+i))+".log"), "first\nsecond\n")
	}
	s := testkit.NewStore(testkit.TempStore(t))
	w := testkit.NewWatcher()
	e := capture.New(capture.Options{ReconcileInterval: time.Hour, Debounce: activePoll, ActiveWindow: time.Hour, MaxParallelParse: 2, MaxBatchBytes: 1}, []provider.Provider{p}, s, w, everything{})
	ctx, cancel := context.WithCancel(context.Background())
	r := &rig{e: e, p: p, w: w, s: s, cancel: cancel, done: make(chan error, 1), ref: ref, ctx: ctx}
	t.Cleanup(func() {
		p.Gate.Open()
		s.Gate.Open()
		if r.started && !r.stopped {
			r.stop(t)
		} else {
			cancel()
		}
	})
	return r
}
func (r *rig) run() { r.started = true; go func() { r.done <- r.e.Run(r.ctx) }() }
func (r *rig) stop(t *testing.T) {
	t.Helper()
	r.cancel()
	err := testkit.Recv(t, r.done, deadline)
	r.stopped = true
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func (r *rig) idle(t *testing.T) { t.Helper(); r.idleAfter(t, time.Time{}) }

func (r *rig) idleAfter(t *testing.T, since time.Time) {
	t.Helper()
	wait(t, func() bool {
		s := r.e.Status()
		return s.State == capture.StateIdle && s.PendingParses == 0 && s.LastReconcile != nil && !s.LastReconcile.Before(since)
	})
}

func (r *rig) use(p provider.Provider) {
	r.e = capture.New(capture.Options{ReconcileInterval: time.Hour, Debounce: activePoll, ActiveWindow: time.Hour, MaxBatchBytes: 1}, []provider.Provider{p}, r.s, r.w, everything{})
}
func TestInitialCaptureAndUnchangedReconcile(t *testing.T) {
	r := newRig(t, 1)
	r.run()
	r.idle(t)
	if n := r.p.Parses(r.ref); n != 2 {
		t.Fatalf("parses %d", n)
	}
	before := r.e.Status().LastReconcile
	r.e.ReconcileNow()
	wait(t, func() bool { return r.e.Status().LastReconcile.After(*before) })
	r.idle(t)
	if r.p.Parses(r.ref) != 2 {
		t.Fatal("unchanged source parsed")
	}
}
func TestStopCommitsParkedBatchAndRestart(t *testing.T) {
	r := newRig(t, 1)
	r.s.Gate.Close()
	r.run()
	r.s.Gate.AwaitArrival(t, deadline)
	r.cancel()
	select {
	case <-r.done:
		t.Fatal("returned before commit")
	default:
	}
	r.s.Gate.Open()
	if err := testkit.Recv(t, r.done, deadline); !errors.Is(err, context.Canceled) {
		t.Fatalf("stop %v", err)
	}
	r.stopped = true
	st, ok, err := r.s.SourceState(context.Background(), r.ref)
	if err != nil || !ok || len(st.Cursor) == 0 {
		t.Fatal("batch not committed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := capture.New(capture.Options{ReconcileInterval: time.Hour, MaxBatchBytes: 1}, []provider.Provider{r.p}, r.s, testkit.NewWatcher(), everything{})
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	wait(t, func() bool { return e.Status().State == capture.StateIdle && e.Status().LastReconcile != nil })
	cancel()
	testkit.Recv(t, done, deadline)
	d, err := storetest.ReadSession(context.Background(), r.s, model.SessionKey{Agent: testkit.Agent, NativeID: "a"})
	if err != nil || len(d.Items) != 2 {
		t.Fatalf("restart data: %+v %v", d, err)
	}
}
func TestGlobalLimitAndSourceSerialization(t *testing.T) {
	r := newRig(t, 4)
	r.p.Gate.Close()
	r.run()
	r.p.Gate.AwaitArrival(t, deadline)
	r.p.Gate.AwaitArrival(t, deadline)
	if r.p.MaxInflight() != 2 {
		t.Fatalf("limit %d", r.p.MaxInflight())
	}
	r.e.ReconcileNow()
	r.w.Send(fswatch.Event{Path: r.ref.Path})
	r.p.Gate.Open()
	r.idle(t)
	if r.p.Overlapped() || r.p.MaxInflight() > 2 {
		t.Fatal("concurrency contract violated")
	}
}
func TestPauseAndResume(t *testing.T) {
	r := newRig(t, 1)
	r.e.Pause()
	r.run()
	wait(t, func() bool { return r.e.Status().State == capture.StatePaused })
	if r.p.Parses(r.ref) != 0 {
		t.Fatal("parsed while paused")
	}
	r.e.Resume()
	r.idle(t)
	r.e.Pause()
	wait(t, func() bool { return r.e.Status().State == capture.StatePaused })
	write(t, r.ref.Path, "first\nsecond\nthird\n")
	r.w.Send(fswatch.Event{Path: r.ref.Path})
	r.e.Resume()
	wait(t, func() bool { return r.p.Parses(r.ref) == 3 })
	r.idle(t)
}
func TestDebounceAndOverflow(t *testing.T) {
	r := newRig(t, 1)
	r.run()
	r.idle(t)
	write(t, r.ref.Path, "first\nsecond\nthird\n")
	for i := 0; i < 8; i++ {
		r.w.Send(fswatch.Event{Path: r.ref.Path})
	}
	wait(t, func() bool { return r.p.Parses(r.ref) >= 3 })
	r.idle(t)
	if r.p.Parses(r.ref) != 3 {
		t.Fatal("duplicate parses")
	}
	write(t, r.ref.Path, "first\nsecond\nthird\nfourth\n")
	r.w.Send(fswatch.Event{Overflow: true})
	wait(t, func() bool { return r.p.Parses(r.ref) == 4 })
	r.idle(t)
}
func TestResetRewriteVersionAndDeletedSource(t *testing.T) {
	r := newRig(t, 1)
	r.run()
	r.idle(t)
	write(t, r.ref.Path, "replacement\n")
	r.e.ReconcileNow()
	wait(t, func() bool {
		st, _, _ := r.s.SourceState(context.Background(), r.ref)
		return strings.HasPrefix(string(st.Fingerprint), "12:")
	})
	r.idle(t)
	d, err := storetest.ReadSession(context.Background(), r.s, model.SessionKey{Agent: testkit.Agent, NativeID: "a"})
	if err != nil || len(d.Items) != 1 || *d.Items[0].Text != "replacement" {
		t.Fatalf("rewrite %+v %v", d, err)
	}
	r.p.SetVersion(2)
	r.e.ReconcileNow()
	wait(t, func() bool { st, _, _ := r.s.SourceState(context.Background(), r.ref); return st.ParserVersion == 2 })
	if err = os.Remove(r.ref.Path); err != nil {
		t.Fatal(err)
	}
	before := r.e.Status().LastReconcile
	r.e.ReconcileNow()
	wait(t, func() bool { return r.e.Status().LastReconcile.After(*before) })
	if _, err = r.s.GetSession(context.Background(), d.Session.Key); err != nil {
		t.Fatal("deleted source lost data")
	}
}
func TestSourceErrorRetriesWithoutAffectingOtherSources(t *testing.T) {
	r := newRig(t, 2)
	r.p.SetFail(func(ref model.SourceRef) error {
		if ref == r.ref {
			return errors.New("temporarily unreadable")
		}
		return nil
	})
	r.run()
	r.idle(t)
	st, _, err := r.s.SourceState(context.Background(), r.ref)
	if err != nil || st.LastError == nil {
		t.Fatal("missing error")
	}
	if _, err = r.s.GetSession(context.Background(), model.SessionKey{Agent: testkit.Agent, NativeID: "b"}); err != nil {
		t.Fatal(err)
	}
	r.p.SetFail(nil)
	r.e.ReconcileNow()
	wait(t, func() bool {
		st, ok, _ := r.s.SourceState(context.Background(), r.ref)
		return ok && st.LastError == nil
	})
	r.idle(t)
}

func TestBrokenSourceStaysCountedUntilItChanges(t *testing.T) {
	r := newRig(t, 2)
	r.p.SetFail(func(ref model.SourceRef) error {
		if ref == r.ref {
			return provider.ErrBroken
		}
		return nil
	})
	errorsAfterReconcile := func() int {
		before := *r.e.Status().LastReconcile
		r.e.ReconcileNow()
		wait(t, func() bool { return r.e.Status().LastReconcile.After(before) })
		r.idle(t)
		return r.e.Status().Agents[0].Errors
	}
	r.run()
	r.idle(t)
	if n := r.e.Status().Agents[0].Errors; n != 1 {
		t.Fatalf("errors %d after the first reconcile, want 1", n)
	}
	parses := r.p.Parses(r.ref)
	if n := errorsAfterReconcile(); n != 1 || r.p.Parses(r.ref) != parses {
		t.Fatalf("errors %d after skipping the unchanged source, want 1; parses %d, want %d", n, r.p.Parses(r.ref), parses)
	}
	r.p.SetFail(nil)
	write(t, r.ref.Path, "replacement\n")
	if n := errorsAfterReconcile(); n != 0 {
		t.Fatalf("errors %d after the source recovered, want 0", n)
	}
}

func TestStoreFailureStopsEngine(t *testing.T) {
	r := newRig(t, 1)
	r.s.SetFail(errors.New("disk full"))
	r.run()
	err := testkit.Recv(t, r.done, deadline)
	r.stopped = true
	if err == nil {
		t.Fatal("store failure hidden")
	}
	if r.e.Status().State != capture.StateError {
		t.Fatal("store error status lost")
	}
}
func TestAppendDuringParseIsReconciled(t *testing.T) {
	r := newRig(t, 1)
	r.run()
	r.idle(t)
	r.s.Gate.Close()
	write(t, r.ref.Path, "first\nsecond\nthird\n")
	r.e.ReconcileNow()
	r.s.Gate.AwaitArrival(t, deadline)
	write(t, r.ref.Path, "first\nsecond\nthird\nfourth\n")
	r.w.Send(fswatch.Event{Overflow: true})
	r.s.Gate.Open()
	wait(t, func() bool {
		d, err := storetest.ReadSession(context.Background(), r.s, model.SessionKey{Agent: testkit.Agent, NativeID: "a"})
		return err == nil && len(d.Items) == 4
	})
	r.idle(t)
}

func replaceAll(model.SourceRef) provider.Mode { return provider.Replace }

func TestReplaceUnitIsRereadWholeAndReplacesItsRows(t *testing.T) {
	r := newRig(t, 1)
	r.p.SetMode(replaceAll)
	r.use(r.p)
	r.run()
	r.idle(t)
	key := model.SessionKey{Agent: testkit.Agent, NativeID: "a"}
	if d, err := storetest.ReadSession(context.Background(), r.s, key); err != nil || len(d.Items) != 2 {
		t.Fatalf("first read %+v %v, want both lines in one batch", d, err)
	}
	write(t, r.ref.Path, "replacement\n")
	since := *r.e.Status().LastReconcile
	r.e.ReconcileNow()
	wait(t, func() bool { return r.e.Status().LastReconcile.After(since) })
	r.idle(t)
	d, err := storetest.ReadSession(context.Background(), r.s, key)
	if err != nil || len(d.Items) != 1 || *d.Items[0].Text != "replacement" {
		t.Fatalf("replaced %+v %v", d, err)
	}
	if st, _, _ := r.s.SourceState(context.Background(), r.ref); st.Cursor != nil {
		t.Fatalf("replace unit saved a cursor %q", st.Cursor)
	}
}

type flaky struct {
	*testkit.Provider
	stat, inventory atomic.Int32
}

var errUnreadable = errors.New("temporarily unreadable")

func (p *flaky) Stat(ctx context.Context, ref model.SourceRef) (provider.Unit, error) {
	if p.stat.Add(-1) >= 0 {
		return provider.Unit{}, errUnreadable
	}
	return p.Provider.Stat(ctx, ref)
}

func (p *flaky) Inventory(ctx context.Context) (provider.Inventory, error) {
	if p.inventory.Add(-1) >= 0 {
		return provider.Inventory{}, errUnreadable
	}
	return p.Provider.Inventory(ctx)
}

func (r *rig) recovered(t *testing.T) {
	t.Helper()
	wait(t, func() bool {
		st, ok, err := r.s.SourceState(context.Background(), r.ref)
		return err == nil && ok && st.LastError == nil && r.e.Status().Agents[0].Errors == 0
	})
	r.idle(t)
}

func TestOneFailedInventoryIsRetriedBeforeTheNextReconcile(t *testing.T) {
	r := newRig(t, 1)
	p := &flaky{Provider: r.p}
	p.inventory.Store(2)
	r.use(p)
	r.run()
	r.recovered(t)
}

func TestARecentSourceIsStillPolledAfterItCouldNotBeRead(t *testing.T) {
	r := newRig(t, 1)
	p := &flaky{Provider: r.p}
	r.use(p)
	r.run()
	r.idle(t)
	p.stat.Store(3)
	wait(t, func() bool { return p.stat.Load() < 0 })
	r.recovered(t)
	parses := r.p.Parses(r.ref)
	f, err := os.OpenFile(r.ref.Path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("third\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	wait(t, func() bool { return r.p.Parses(r.ref) > parses })
}

func TestTheErrorOfASourceThatIsGoneIsClearedAndItsDataStays(t *testing.T) {
	for _, restart := range []bool{false, true} {
		r := newRig(t, 2)
		r.run()
		r.idle(t)
		r.p.SetFail(func(ref model.SourceRef) error {
			if ref == r.ref {
				return errUnreadable
			}
			return nil
		})
		write(t, r.ref.Path, "replacement\n")
		r.e.ReconcileNow()
		wait(t, func() bool { return r.e.Status().Agents[0].Errors == 1 })
		r.idle(t)
		if restart {
			r.stop(t)
			r.use(r.p)
			r.ctx, r.cancel = context.WithCancel(context.Background())
			r.stopped = false
		}
		if err := os.Remove(r.ref.Path); err != nil {
			t.Fatal(err)
		}
		if restart {
			r.run()
		} else {
			r.e.ReconcileNow()
		}
		wait(t, func() bool {
			failed, err := r.s.SourceErrors(context.Background(), 0)
			return err == nil && len(failed) == 0
		})
		r.idle(t)
		if n := r.e.Status().Agents[0].Errors; n != 0 {
			t.Fatalf("restart %v: errors %d, want 0", restart, n)
		}
		if _, err := r.s.GetSession(context.Background(), model.SessionKey{Agent: testkit.Agent, NativeID: "a"}); err != nil {
			t.Fatal(err)
		}
	}
}
