// Package capture keeps the store in sync with all providers.
package capture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"sync"
	"time"

	"asx/internal/config"
	"asx/internal/fswatch"
	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/store"
)

type Engine struct {
	cfg       config.Config
	providers []provider.Provider
	store     store.Store
	watcher   fswatch.Watcher
	mu        sync.Mutex
	status    Status
	paused    bool
	running   bool
	wake      chan struct{}
}

func New(cfg config.Config, providers []provider.Provider, st store.Store, w fswatch.Watcher) *Engine {
	if cfg.ReconcileInterval <= 0 {
		cfg.ReconcileInterval = time.Hour
	}
	if cfg.Debounce <= 0 {
		cfg.Debounce = time.Millisecond
	}
	if cfg.MaxParallelParse <= 0 {
		cfg.MaxParallelParse = 1
	}
	return &Engine{cfg: cfg, providers: providers, store: st, watcher: w, wake: make(chan struct{}, 1), status: Status{State: StateStopped}}
}
func (e *Engine) Pause()  { e.mu.Lock(); e.paused = true; e.mu.Unlock(); e.ReconcileNow() }
func (e *Engine) Resume() { e.mu.Lock(); e.paused = false; e.mu.Unlock(); e.ReconcileNow() }
func (e *Engine) ReconcileNow() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}
func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.status
	s.Agents = append([]AgentStatus(nil), s.Agents...)
	for i := range s.Agents {
		if v := s.Agents[i].Detection.Version; v != nil {
			x := *v
			s.Agents[i].Detection.Version = &x
		}
	}
	if s.LastReconcile != nil {
		x := *s.LastReconcile
		s.LastReconcile = &x
	}
	return s
}

type job struct {
	p           provider.Provider
	ref         model.SourceRef
	fingerprint model.Fingerprint
	state       store.SourceState
	resets      int
}
type result struct {
	job          job
	more         bool
	err          error
	storeFailure bool
}

// Run owns scheduling; workers own one batch each. This lets pause and stop
// take effect between batches without losing an already-started commit.
func (e *Engine) Run(ctx context.Context) (runErr error) {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return errors.New("capture: already running")
	}
	e.running = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.running = false
		if runErr != nil && !errors.Is(runErr, context.Canceled) {
			e.status.State = StateError
		} else {
			e.status.State = StateStopped
		}
		e.status.PendingParses = 0
		e.mu.Unlock()
	}()
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	ticker := time.NewTicker(e.cfg.ReconcileInterval)
	defer ticker.Stop()
	timer := time.NewTimer(time.Hour)
	if !timer.Stop() {
		<-timer.C
	}
	defer timer.Stop()
	var debounce <-chan time.Time
	var events <-chan fswatch.Event
	var watchCancel context.CancelFunc
	var watched []string
	defer func() {
		if watchCancel != nil {
			watchCancel()
			if events != nil {
				for range events {
				}
			}
		}
	}()
	pending := map[model.SourceRef]job{}
	active := map[model.SourceRef]bool{}
	dirty := newSourceDebouncer(e.cfg.Debounce)
	armDebounce := func() {
		if due, ok := dirty.next(); ok {
			timer.Reset(time.Until(due))
			debounce = timer.C
		} else {
			timer.Stop()
			debounce = nil
		}
	}
	recheck := map[model.SourceRef]provider.Provider{}
	done := make(chan result, e.cfg.MaxParallelParse)
	inflight := 0
	initial := true
	needReconcile := true
	var fatal error
	enqueue := func(p provider.Provider, ref model.SourceRef) error {
		fp, err := p.Fingerprint(runCtx, ref)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return e.store.MarkSourceError(runCtx, ref, err.Error())
		}
		st, ok, err := e.store.SourceState(runCtx, ref)
		if err != nil {
			return err
		}
		if !ok || st.LastError != nil || st.ParserVersion != p.ParserVersion() || fp.Size != st.Fingerprint.Size || !fp.ModTime.Equal(st.Fingerprint.ModTime) {
			pending[ref] = job{p: p, ref: ref, fingerprint: fp, state: st}
		}
		return nil
	}
	reconcile := func() error {
		var agents []AgentStatus
		var roots []string
		for _, p := range e.providers {
			detection, err := p.Detect(runCtx)
			if err != nil {
				agents = append(agents, AgentStatus{Agent: p.Agent(), Detection: detection, Errors: 1})
				continue
			}
			a := AgentStatus{Agent: p.Agent(), Detection: detection}
			if detection.Installed {
				r, err := p.WatchRoots(runCtx)
				if err != nil {
					a.Errors++
				} else {
					roots = append(roots, r...)
				}
			}
			agents = append(agents, a)
		}
		sort.Strings(roots)
		if !reflect.DeepEqual(roots, watched) {
			if watchCancel != nil {
				watchCancel()
				if events != nil {
					for range events {
					}
				}
			}
			watchCtx, stop := context.WithCancel(runCtx)
			var err error
			events, err = e.watcher.Watch(watchCtx, roots)
			if err != nil {
				stop()
				watchCancel = nil
				return fmt.Errorf("capture: watch: %w", err)
			}
			watchCancel = stop
			watched = append([]string(nil), roots...)
		}
		for i, p := range e.providers {
			if !agents[i].Detection.Installed {
				continue
			}
			refs, err := p.Discover(runCtx)
			if err != nil {
				agents[i].Errors++
				continue
			}
			agents[i].Sources = len(refs)
			for _, ref := range refs {
				if active[ref] {
					recheck[ref] = p
					continue
				}
				if err = enqueue(p, ref); err != nil {
					return err
				}
			}
		}
		now := time.Now()
		e.mu.Lock()
		e.status.Agents = agents
		e.status.LastReconcile = &now
		e.mu.Unlock()
		return nil
	}
	for {
		if runCtx.Err() != nil || fatal != nil {
			cancel()
			if inflight == 0 {
				if fatal != nil {
					return fatal
				}
				return ctx.Err()
			}
		}
		e.mu.Lock()
		paused := e.paused
		e.mu.Unlock()
		if runCtx.Err() == nil && fatal == nil {
			if needReconcile && !paused {
				if err := reconcile(); err != nil {
					if runCtx.Err() == nil {
						fatal = err
					}
				}
				needReconcile = false
			}
			for !paused && fatal == nil && inflight < e.cfg.MaxParallelParse {
				var selected job
				found := false
				for ref, j := range pending {
					if active[ref] {
						continue
					}
					if !found || j.fingerprint.ModTime.After(selected.fingerprint.ModTime) || (j.fingerprint.ModTime.Equal(selected.fingerprint.ModTime) && ref.Path < selected.ref.Path) {
						selected = j
						found = true
					}
				}
				if !found {
					break
				}
				e.mu.Lock()
				if e.paused {
					e.mu.Unlock()
					break
				}
				delete(pending, selected.ref)
				active[selected.ref] = true
				inflight++
				go func(j job) { done <- e.runBatch(runCtx, j) }(selected)
				e.mu.Unlock()
			}
		}
		e.mu.Lock()
		e.status.PendingParses = len(pending) + inflight
		switch {
		case fatal != nil:
			e.status.State = StateError
		case paused:
			e.status.State = StatePaused
		case initial && (len(pending) > 0 || inflight > 0):
			e.status.State = StateBackfill
		default:
			initial = false
			e.status.State = StateIdle
		}
		e.mu.Unlock()
		if (runCtx.Err() != nil || fatal != nil) && inflight == 0 {
			continue
		}
		select {
		case <-runCtx.Done():
			// Drain workers directly: a cancelled context is permanently ready and
			// must not starve completion or spin while a commit is parked.
			for inflight > 0 {
				r := <-done
				inflight--
				if r.storeFailure && fatal == nil {
					fatal = r.err
				}
			}
		case r := <-done:
			inflight--
			delete(active, r.job.ref)
			if r.err != nil {
				e.mu.Lock()
				for i := range e.status.Agents {
					if e.status.Agents[i].Agent == r.job.ref.Agent {
						e.status.Agents[i].Errors++
					}
				}
				e.mu.Unlock()
			}
			if r.storeFailure {
				fatal = r.err
			} else if r.more {
				if _, exists := pending[r.job.ref]; !exists {
					pending[r.job.ref] = r.job
				}
			} else if p, ok := recheck[r.job.ref]; ok {
				delete(recheck, r.job.ref)
				if err := enqueue(p, r.job.ref); err != nil {
					fatal = err
				}
			}
		case <-e.wake:
			needReconcile = true
		case <-ticker.C:
			needReconcile = true
		case ev, ok := <-events:
			if !ok {
				events = nil
				watched = nil
				needReconcile = true
				break
			}
			if ev.Overflow {
				needReconcile = true
			} else {
				now := time.Now()
				for _, p := range e.providers {
					if ref, ok := p.SourceFor(ev.Path); ok {
						dirty.add(now, p, ref)
					}
				}
				armDebounce()
			}
		case now := <-debounce:
			ready := dirty.ready(now)
			armDebounce()
			if paused {
				needReconcile = true
			} else {
				for _, source := range ready {
					if active[source.ref] {
						recheck[source.ref] = source.provider
					} else if err := enqueue(source.provider, source.ref); err != nil {
						fatal = err
					}
				}
			}
		}
	}
}
func (e *Engine) runBatch(ctx context.Context, j job) result {
	out := result{job: j}
	commitCtx := context.WithoutCancel(ctx)
	fail := func(err error) result {
		if ctx.Err() != nil {
			return out
		}
		if os.IsNotExist(err) {
			return out
		}
		if writeErr := e.store.MarkSourceError(commitCtx, j.ref, err.Error()); writeErr != nil {
			out.err = writeErr
			out.storeFailure = true
		} else {
			out.err = err
		}
		return out
	}
	reset := func() error {
		if err := e.store.ResetSource(commitCtx, j.ref); err != nil {
			return err
		}
		j.state = store.SourceState{Ref: j.ref}
		return nil
	}
	if j.state.ParserVersion != 0 && j.state.ParserVersion != j.p.ParserVersion() {
		if err := reset(); err != nil {
			out.err = err
			out.storeFailure = true
			return out
		}
	}
	for {
		res, err := j.p.Parse(ctx, j.ref, j.state.Cursor, provider.Limits{MaxBytes: e.cfg.MaxBatchBytes})
		if err != nil {
			return fail(err)
		}
		if res.Reset {
			j.resets++
			if j.resets > 1 {
				return fail(errors.New("capture: repeated source reset"))
			}
			if err := reset(); err != nil {
				out.err = err
				out.storeFailure = true
				return out
			}
			continue
		}
		if res.More && (len(res.Next) == 0 || string(res.Next) == string(j.state.Cursor)) {
			return fail(errors.New("capture: parser made no progress"))
		}
		j.state.Ref = j.ref
		j.state.Cursor = res.Next
		j.state.ParserVersion = j.p.ParserVersion()
		j.state.LastError = nil
		if !res.More {
			j.state.Fingerprint = j.fingerprint
		}
		// Diagnosis time belongs to capture, not deterministic format parsing.
		for i := range res.Batch.Diagnostics {
			if res.Batch.Diagnostics[i].At.IsZero() {
				res.Batch.Diagnostics[i].At = time.Now().UTC().Truncate(time.Millisecond)
			}
		}
		// Once Parse produced a batch, finish its atomic commit even on shutdown.
		if err := e.store.Apply(commitCtx, j.state, res.Batch); err != nil {
			out.err = err
			out.storeFailure = true
			return out
		}
		out.job = j
		out.more = res.More
		return out
	}
}

type State string

const (
	StateStopped  State = "stopped"
	StateBackfill State = "backfill"
	StateIdle     State = "idle"
	StatePaused   State = "paused"
	StateError    State = "error"
)

type Status struct {
	State         State
	Agents        []AgentStatus
	PendingParses int
	LastReconcile *time.Time
}
type AgentStatus struct {
	Agent     model.Agent
	Detection provider.Detection
	Sources   int
	Errors    int
}
