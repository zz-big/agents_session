// Package capture keeps the store in sync with all providers.
// Rules: docs/capture.md; tests use testkit fakes and memstore.
package capture

import (
	"context"
	"errors"
	"fmt"
	"time"

	"asx/internal/config"
	"asx/internal/fswatch"
	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/store"
)

// Engine is the only caller of store.Writer.
type Engine struct {
	cfg       config.Config
	providers []provider.Provider
	store     store.Store
	watcher   fswatch.Watcher
}

func New(cfg config.Config, providers []provider.Provider, st store.Store, w fswatch.Watcher) *Engine {
	return &Engine{cfg: cfg, providers: providers, store: st, watcher: w}
}

// Run blocks until ctx is done, then waits for in-flight writes.
func (e *Engine) Run(ctx context.Context) error {
	return fmt.Errorf("capture: run: %w", errors.ErrUnsupported) // TODO: implement
}

func (e *Engine) Pause()         {}
func (e *Engine) Resume()        {} // reconciles immediately
func (e *Engine) ReconcileNow()  {} // non-blocking
func (e *Engine) Status() Status { return Status{State: StateStopped} }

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
