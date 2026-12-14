package capture

import (
	"context"
	"errors"
	"sync"
	"time"

	"asx/internal/fswatch"
	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/store"
)

type Engine struct {
	cfg       Options
	providers []provider.Provider
	store     store.Store
	projects  Scope
	watcher   fswatch.Watcher
	mu        sync.Mutex
	status    Status
	paused    bool
	running   bool
	wake      chan struct{}
	subs      map[chan struct{}]struct{}
	dirty     bool
}

func New(cfg Options, providers []provider.Provider, st store.Store, w fswatch.Watcher) *Engine {
	if cfg.ReconcileInterval <= 0 {
		cfg.ReconcileInterval = time.Hour
	}
	if cfg.Debounce <= 0 {
		cfg.Debounce = time.Millisecond
	}
	if cfg.MaxParallelParse <= 0 {
		cfg.MaxParallelParse = 1
	}
	return &Engine{cfg: cfg, providers: providers, store: st, projects: unscoped{}, watcher: w, wake: make(chan struct{}, 1), subs: map[chan struct{}]struct{}{}, status: Status{State: StateStopped}}
}

func NewScoped(cfg Options, ps []provider.Provider, st store.Store, w fswatch.Watcher, scope Scope) *Engine {
	if scope == nil {
		panic("capture: project scope is required")
	}
	e := New(cfg, ps, st, w)
	e.projects = scope
	return e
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
	s.Failures = append([]SourceFailure(nil), s.Failures...)
	return s
}

func (e *Engine) Changes(ctx context.Context) <-chan struct{} {
	ch := make(chan struct{}, 1)
	e.mu.Lock()
	e.subs[ch] = struct{}{}
	e.mu.Unlock()
	go func() {
		<-ctx.Done()
		e.mu.Lock()
		delete(e.subs, ch)
		e.mu.Unlock()
	}()
	return ch
}

func (e *Engine) notifyLocked() {
	e.dirty = false
	for ch := range e.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

type job struct {
	p          provider.Provider
	unit       provider.Unit
	state      store.SourceState
	resets     int
	generation uint64
}
type result struct {
	job          job
	more         bool
	committed    bool
	err          error
	storeFailure bool
}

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
			e.status.State, e.status.Err = StateError, runErr
		} else {
			e.status.State, e.status.Err = StateStopped, nil
		}
		e.status.PendingParses = 0
		e.notifyLocked()
		e.mu.Unlock()
	}()
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	state := newRunState(e, runCtx)
	defer state.close()
	return state.run(cancel)
}

func (e *Engine) isPaused() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.paused }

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
	Commits       uint64
	Failures      []SourceFailure
	Err           error
}

type SourceFailure struct {
	Ref    model.SourceRef
	Error  string
	Broken bool
	At     time.Time
}
type AgentStatus struct {
	Agent     model.Agent
	Detection provider.Detection
	Sources   int
	Errors    int
}
