// Package capture keeps the store in sync with all providers.
package capture

import (
	"context"
	"errors"
	"sync"
	"time"

	"asx/internal/config"
	"asx/internal/fswatch"
	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
	"asx/internal/store"
)

type Engine struct {
	cfg       config.Config
	providers []provider.Provider
	store     store.Store
	projects  *projects.Manager
	watcher   fswatch.Watcher
	mu        sync.Mutex
	status    Status
	paused    bool
	running   bool
	wake      chan struct{}
}

// New is the unrestricted low-level engine constructor used by engine tests.
// Application and developer entry points must use NewScoped through app.New.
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

// NewScoped is the production constructor. A missing project manager is a
// programming error, never a request for unrestricted capture.
func NewScoped(cfg config.Config, ps []provider.Provider, st store.Store, w fswatch.Watcher, scope *projects.Manager) *Engine {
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
	return s
}

type job struct {
	p           provider.Provider
	ref         model.SourceRef
	fingerprint model.Fingerprint
	state       store.SourceState
	resets      int
	lease       *projects.Lease
}
type result struct {
	job          job
	more         bool
	err          error
	storeFailure bool
}

// Run owns scheduling; workers own one batch each. All mutable queue state
// belongs to this invocation; only public control and status use Engine.mu.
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
}
type AgentStatus struct {
	Agent     model.Agent
	Detection provider.Detection
	Sources   int
	Errors    int
}
