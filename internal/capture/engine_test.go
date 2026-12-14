package capture_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"asx/internal/capture"
	"asx/internal/fswatch"
	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/store/storetest"
	"asx/internal/testkit"
)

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
	e := capture.New(capture.Options{ReconcileInterval: time.Hour, Debounce: activePoll, ActiveWindow: time.Hour, MaxParallelParse: 2, MaxBatchBytes: 1}, []provider.Provider{p}, s, w)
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
	r.e = capture.New(capture.Options{ReconcileInterval: time.Hour, Debounce: 10 * time.Millisecond, MaxBatchBytes: 1}, []provider.Provider{p}, r.s, r.w)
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
	e := capture.New(capture.Options{ReconcileInterval: time.Hour, MaxBatchBytes: 1}, []provider.Provider{r.p}, r.s, testkit.NewWatcher())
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
func TestUninstalledProviderIsRechecked(t *testing.T) {
	r := newRig(t, 1)
	r.p.SetInstalled(false)
	r.run()
	r.idle(t)
	if r.e.Status().Agents[0].Detection.Installed || r.p.Parses(r.ref) != 0 {
		t.Fatal("uninstalled provider parsed")
	}
	r.p.SetInstalled(true)
	r.e.ReconcileNow()
	wait(t, func() bool { return r.p.Parses(r.ref) == 2 })
	r.idle(t)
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
func TestAppendsToAHeldOpenSourceAreCapturedWithoutAFileEvent(t *testing.T) {
	r := newRig(t, 1)
	r.run()
	r.idle(t)
	write(t, r.ref.Path, "first\nsecond\nthird\n")
	wait(t, func() bool {
		d, err := storetest.ReadSession(context.Background(), r.s, model.SessionKey{Agent: testkit.Agent, NativeID: "a"})
		return err == nil && len(d.Items) == 3
	})
}
func TestSourcesQuietLongerThanTheActiveWindowWaitForAFileEvent(t *testing.T) {
	r := newRig(t, 1)
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(r.ref.Path, old, old); err != nil {
		t.Fatal(err)
	}
	r.run()
	r.idle(t)
	if err := os.WriteFile(r.ref.Path, []byte("first\nsecond\nthird\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(r.ref.Path, old.Add(time.Second), old.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * activePoll)
	if n := r.p.Parses(r.ref); n != 2 {
		t.Fatalf("quiet source polled: %d parses", n)
	}
	r.w.Send(fswatch.Event{Path: r.ref.Path})
	wait(t, func() bool { return r.p.Parses(r.ref) == 3 })
}
func TestMostRecentSourceFirst(t *testing.T) {
	r := newRig(t, 3)
	for i := 0; i < 3; i++ {
		path := filepath.Join(r.p.Root(), string(rune('a'+i))+".log")
		when := time.Unix(int64(100+i), 0)
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
	}
	r.p.Gate.Close()
	r.run()
	r.p.Gate.AwaitArrival(t, deadline)
	r.p.Gate.AwaitArrival(t, deadline)
	if r.p.Parses(r.ref) != 0 {
		t.Fatal("oldest source dispatched before recent ones")
	}
	r.p.Gate.Open()
	r.idle(t)
}
func TestPeriodicReconcile(t *testing.T) {
	home := t.TempDir()
	p := testkit.NewProvider(home)
	path := filepath.Join(p.Root(), "a.log")
	write(t, path, "first\n")
	e := capture.New(capture.Options{ReconcileInterval: 10 * time.Millisecond}, []provider.Provider{p}, testkit.TempStore(t), testkit.NewWatcher())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	t.Cleanup(func() { cancel(); testkit.Recv(t, done, deadline) })
	wait(t, func() bool { return p.Parses(model.SourceRef{Agent: testkit.Agent, Path: path}) == 1 })
	write(t, path, "first\nsecond\n")
	wait(t, func() bool { return p.Parses(model.SourceRef{Agent: testkit.Agent, Path: path}) >= 2 })
}

type resetting struct{ *testkit.Provider }

func (p resetting) Parse(context.Context, model.SourceRef, model.Cursor, provider.Limits) (provider.ParseResult, error) {
	return provider.ParseResult{Reset: true}, nil
}
func TestRepeatedResetBecomesSourceError(t *testing.T) {
	r := newRig(t, 1)
	r.e = capture.New(capture.Options{ReconcileInterval: time.Hour}, []provider.Provider{resetting{r.p}}, r.s, r.w)
	r.run()
	r.idle(t)
	st, ok, err := r.s.SourceState(context.Background(), r.ref)
	if err != nil || !ok || st.LastError == nil {
		t.Fatal("repeated reset not recorded")
	}
}

func TestDiagnosticFirstSeenTime(t *testing.T) {
	r := newRig(t, 1)
	write(t, r.ref.Path, "!bad\n")
	r.run()
	r.idle(t)
	first, err := r.s.Diagnostics(context.Background(), 0)
	if err != nil || len(first) != 1 || first[0].At.IsZero() {
		t.Fatal("missing first-seen timestamp")
	}
	write(t, r.ref.Path, "!bad\nnext\n")
	r.e.ReconcileNow()
	wait(t, func() bool {
		d, err := storetest.ReadSession(context.Background(), r.s, model.SessionKey{Agent: testkit.Agent, NativeID: "a"})
		return err == nil && len(d.Items) == 1
	})
	r.idle(t)
	next, err := r.s.Diagnostics(context.Background(), 0)
	if err != nil || len(next) != 1 || !next[0].At.Equal(first[0].At) {
		t.Fatal("diagnostic first-seen time changed")
	}
}

func TestUnrelatedEventsDoNotDelayCapture(t *testing.T) {
	r := newRig(t, 1)
	r.run()
	r.idle(t)
	r.p.Gate.Close()
	write(t, r.ref.Path, "first\nsecond\nthird\n")
	r.w.Send(fswatch.Event{Path: r.ref.Path})
	noiseCtx, stopNoise := context.WithCancel(context.Background())
	noiseDone := make(chan struct{})
	go func() {
		defer close(noiseDone)
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-noiseCtx.Done():
				return
			case <-ticker.C:
				r.w.Send(fswatch.Event{Path: filepath.Join(r.p.Root(), "unrelated.txt")})
			}
		}
	}()
	t.Cleanup(func() { stopNoise(); testkit.Closed(t, noiseDone, deadline) })
	r.p.Gate.AwaitArrival(t, deadline)
	stopNoise()
	testkit.Closed(t, noiseDone, deadline)
	r.p.Gate.Open()
	r.idle(t)
}

type vanishing struct{ *testkit.Provider }

func (p vanishing) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	if filepath.Base(ref.Path) == "a.log" {
		return provider.ParseResult{}, fmt.Errorf("fake: open %s: %w", ref.Path, fs.ErrNotExist)
	}
	return p.Provider.Parse(ctx, ref, cur, lim)
}

func TestWrappedNotExistSkipsTheSourceWithoutAnError(t *testing.T) {
	r := newRig(t, 2)
	r.e = capture.New(capture.Options{ReconcileInterval: time.Hour}, []provider.Provider{vanishing{r.p}}, r.s, r.w)
	r.run()
	r.idle(t)
	if _, ok, err := r.s.SourceState(context.Background(), r.ref); err != nil || ok {
		t.Fatalf("vanished source has state: ok=%v err=%v", ok, err)
	}
	other := model.SourceRef{Agent: testkit.Agent, Path: filepath.Join(r.p.Root(), "b.log")}
	if st, ok, err := r.s.SourceState(context.Background(), other); err != nil || !ok || st.LastError != nil {
		t.Fatalf("other source not captured: %+v ok=%v err=%v", st, ok, err)
	}
}

func TestBrokenSourceWaitsForAChangeBeforeRetrying(t *testing.T) {
	r := newRig(t, 1)
	r.p.SetFail(func(model.SourceRef) error { return fmt.Errorf("fake: unusable: %w", provider.ErrBroken) })
	r.run()
	r.idle(t)
	reconcile := func() {
		before := r.e.Status().LastReconcile
		r.e.ReconcileNow()
		wait(t, func() bool { return r.e.Status().LastReconcile.After(*before) })
		r.idle(t)
	}
	reconcile()
	reconcile()
	if n := r.p.Parses(r.ref); n != 1 {
		t.Fatalf("unchanged broken source parsed %d times, want 1", n)
	}
	r.p.SetFail(nil)
	write(t, r.ref.Path, "first\nsecond\nthird\n")
	reconcile()
	st, ok, err := r.s.SourceState(context.Background(), r.ref)
	if err != nil || !ok || st.LastError != nil || r.p.Parses(r.ref) < 2 {
		t.Fatalf("changed source not recaptured: %+v ok=%v err=%v parses=%d", st, ok, err, r.p.Parses(r.ref))
	}
}

func TestTransientErrorRetriesOnTheNextReconcile(t *testing.T) {
	r := newRig(t, 1)
	r.p.SetFail(func(model.SourceRef) error { return errors.New("fake: busy") })
	r.run()
	r.idle(t)
	r.p.SetFail(nil)
	before := r.e.Status().LastReconcile
	r.e.ReconcileNow()
	wait(t, func() bool { return r.e.Status().LastReconcile.After(*before) })
	r.idle(t)
	st, ok, err := r.s.SourceState(context.Background(), r.ref)
	if err != nil || !ok || st.LastError != nil {
		t.Fatalf("transient error not retried: %+v ok=%v err=%v", st, ok, err)
	}
}

func reconcileOnce(t *testing.T, r *rig) {
	t.Helper()
	before := r.e.Status().LastReconcile
	r.e.ReconcileNow()
	wait(t, func() bool { return r.e.Status().LastReconcile.After(*before) })
	r.idle(t)
}

func TestFailuresNameBrokenAndTransientSourcesUntilTheyRecover(t *testing.T) {
	r := newRig(t, 1)
	r.p.SetFail(func(model.SourceRef) error { return fmt.Errorf("fake: unusable: %w", provider.ErrBroken) })
	r.run()
	r.idle(t)
	if f := r.e.Status().Failures; len(f) != 1 || f[0].Ref != r.ref || !f[0].Broken || !strings.Contains(f[0].Error, "unusable") {
		t.Fatalf("broken failures %+v", f)
	}
	r.p.SetFail(func(model.SourceRef) error { return errors.New("fake: busy") })
	write(t, r.ref.Path, "first\nsecond\nthird\n")
	reconcileOnce(t, r)
	if f := r.e.Status().Failures; len(f) != 1 || f[0].Broken || !strings.Contains(f[0].Error, "busy") {
		t.Fatalf("transient failures %+v", f)
	}
	r.p.SetFail(nil)
	reconcileOnce(t, r)
	if f := r.e.Status().Failures; len(f) != 0 {
		t.Fatalf("recovered source still failing: %+v", f)
	}
}

func TestFailuresForgetSourcesThatVanish(t *testing.T) {
	r := newRig(t, 1)
	r.p.SetFail(func(model.SourceRef) error { return errors.New("fake: busy") })
	r.run()
	r.idle(t)
	if len(r.e.Status().Failures) != 1 {
		t.Fatalf("failures %+v", r.e.Status().Failures)
	}
	if err := os.Remove(r.ref.Path); err != nil {
		t.Fatal(err)
	}
	reconcileOnce(t, r)
	if f := r.e.Status().Failures; len(f) != 0 {
		t.Fatalf("vanished source still failing: %+v", f)
	}
}

func TestChangesSignalCommittedBatches(t *testing.T) {
	r := newRig(t, 1)
	changes := r.e.Changes(r.ctx)
	r.run()
	r.idle(t)
	testkit.Recv(t, changes, deadline)
	commits := r.e.Status().Commits
	if commits != 2 {
		t.Fatalf("commits %d, want one per line", commits)
	}
	write(t, r.ref.Path, "first\nsecond\nthird\n")
	r.e.ReconcileNow()
	for r.e.Status().Commits == commits {
		testkit.Recv(t, changes, deadline)
	}
}

type twoSessions struct{ *testkit.Provider }

func (p twoSessions) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	res, err := p.Provider.Parse(ctx, ref, cur, lim)
	res.Batch.Turns = append(res.Batch.Turns, model.Turn{Session: model.SessionKey{Agent: testkit.Agent, NativeID: "someone-else"}})
	return res, err
}

func TestUnscopedCaptureRejectsABatchSpanningTwoSessions(t *testing.T) {
	r := newRig(t, 1)
	r.e = capture.New(capture.Options{ReconcileInterval: time.Hour}, []provider.Provider{twoSessions{r.p}}, r.s, r.w)
	r.run()
	r.idle(t)
	if _, err := r.s.GetSession(context.Background(), model.SessionKey{Agent: testkit.Agent, NativeID: "a"}); err == nil {
		t.Fatal("a batch spanning two sessions was committed")
	}
	failures := r.e.Status().Failures
	if len(failures) != 1 || !failures[0].Broken || !strings.Contains(failures[0].Error, capture.ErrConflict.Error()) {
		t.Fatalf("failures %+v, want one broken conflict", failures)
	}
}

type rescanning struct{ *testkit.Provider }

func (p rescanning) Route(path string) provider.Route {
	if filepath.Base(path) == "catalog.db" {
		return provider.Route{Rescan: true}
	}
	return p.Provider.Route(path)
}

func TestRouteRescanTriggersAFullReconcile(t *testing.T) {
	r := newRig(t, 1)
	r.e = capture.New(capture.Options{ReconcileInterval: time.Hour, Debounce: 10 * time.Millisecond}, []provider.Provider{rescanning{r.p}}, r.s, r.w)
	r.run()
	r.idle(t)
	before := *r.e.Status().LastReconcile
	r.w.Send(fswatch.Event{Path: filepath.Join(r.p.Root(), "catalog.db")})
	wait(t, func() bool { return r.e.Status().LastReconcile.After(before) })
}

type wholeButContinuing struct{ *testkit.Provider }

func (p wholeButContinuing) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	res, err := p.Provider.Parse(ctx, ref, cur, provider.Limits{MaxBytes: 1})
	res.More = true
	return res, err
}

func TestReplaceUnitThatAsksToContinueIsBroken(t *testing.T) {
	r := newRig(t, 1)
	r.p.SetMode(replaceAll)
	r.e = capture.New(capture.Options{ReconcileInterval: time.Hour}, []provider.Provider{wholeButContinuing{r.p}}, r.s, r.w)
	r.run()
	r.idle(t)
	if _, err := r.s.GetSession(context.Background(), model.SessionKey{Agent: testkit.Agent, NativeID: "a"}); err == nil {
		t.Fatal("a whole-unit parse that asked to continue was committed")
	}
	failures := r.e.Status().Failures
	if len(failures) != 1 || !failures[0].Broken {
		t.Fatalf("failures %+v, want one broken source", failures)
	}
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

func TestErrorsRecordedDuringReconcileAreCountedForTheAgent(t *testing.T) {
	r := newRig(t, 1)
	r.p.SetMode(func(model.SourceRef) provider.Mode { return 0 })
	r.run()
	r.idle(t)
	s := r.e.Status()
	if len(s.Failures) != 1 || len(s.Agents) != 1 || s.Agents[0].Errors != 1 {
		t.Fatalf("failures %+v agents %+v, want one counted error", s.Failures, s.Agents)
	}
}
