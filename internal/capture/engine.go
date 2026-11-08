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
