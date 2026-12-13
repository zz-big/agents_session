// Package app is the composition root: the only place that knows concrete
// implementations. Its lifecycle is the app process's.
package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"asx/internal/capture"
	"asx/internal/config"
	"asx/internal/fswatch"
	"asx/internal/projects"
	"asx/internal/provider/all"
	"asx/internal/service"
	"asx/internal/store"
	"asx/internal/store/sqlite"
)

type Core struct {
	Sessions *service.Sessions
	Control  *service.Control
	Desktop  *service.Desktop

	store    store.Store
	lock     *os.File
	engine   *capture.Engine
	scope    *projects.Manager
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	mu       sync.Mutex
	started  bool
	stopped  bool
	stopOnce sync.Once
	stopErr  error
}

// ErrInUse means another process holds the data directory for writing.
var ErrInUse = errors.New("app: data directory is in use by another asx process")

// New takes the data directory's write lock, so a second app or dev runner on
// the same directory fails fast instead of interleaving writes. The lock is a
// flock: the OS releases it when the process exits, even on a crash.
func New(cfg config.Config) (*Core, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(cfg.DataDir, "asx.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w: %s", ErrInUse, cfg.DataDir)
		}
		return nil, err
	}
	st, err := sqlite.Open(cfg.DBPath, sqlite.ReadWrite)
	if err != nil {
		lock.Close()
		return nil, err
	}
	ps := all.Providers(cfg.Home)
	scope, err := projects.New(cfg.DataDir, ps)
	if err != nil {
		st.Close()
		lock.Close()
		return nil, err
	}
	eng := capture.NewScoped(captureOptions(cfg), ps, st, fswatch.New(), scope)
	control := service.NewControl(eng)
	return &Core{
		Sessions: service.NewSessions(st),
		Control:  control,
		Desktop:  service.NewDesktop(st, scope, control),
		store:    st,
		lock:     lock,
		engine:   eng,
		scope:    scope,
	}, nil
}

// captureOptions maps the configured defaults onto the engine's own options,
// so capture does not depend on paths it never uses.
func captureOptions(cfg config.Config) capture.Options {
	return capture.Options{
		ReconcileInterval: cfg.ReconcileInterval,
		Debounce:          cfg.Debounce,
		MaxParallelParse:  cfg.MaxParallelParse,
		MaxBatchBytes:     cfg.MaxBatchBytes,
	}
}

func (c *Core) Start() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started || c.stopped {
		return
	}
	c.started = true
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		if err := c.engine.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			fmt.Fprintln(os.Stderr, "capture:", err) // TODO: route to logging and diagnostics
		}
	}()
}

// Stop waits for in-flight writes, then closes the database. A Core is
// single-use: a restart is a new Core.
func (c *Core) Stop() error {
	c.stopOnce.Do(func() {
		c.mu.Lock()
		c.stopped = true
		if c.cancel != nil {
			c.cancel()
		}
		c.mu.Unlock()
		c.wg.Wait()
		c.stopErr = errors.Join(c.store.Close(), c.lock.Close())
	})
	return c.stopErr
}

// OpenReadOnly is for the CLI; it never starts capture.
func OpenReadOnly(cfg config.Config) (*service.Sessions, func() error, error) {
	if _, err := os.Stat(cfg.DBPath); err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("database not found at %s; start the app to create it: %w", cfg.DBPath, err)
		}
		return nil, nil, err
	}
	st, err := sqlite.Open(cfg.DBPath, sqlite.ReadOnly)
	if err != nil {
		return nil, nil, err
	}
	return service.NewSessions(st), st.Close, nil
}
