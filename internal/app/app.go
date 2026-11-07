// Package app is the composition root: the only place that knows concrete
// implementations. Its lifecycle is the app process's.
package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"asx/internal/capture"
	"asx/internal/config"
	"asx/internal/fswatch"
	"asx/internal/provider/all"
	"asx/internal/service"
	"asx/internal/store"
	"asx/internal/store/sqlite"
)

type Core struct {
	Sessions *service.Sessions
	Control  *service.Control

	store    store.Store
	engine   *capture.Engine
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	mu       sync.Mutex
	started  bool
	stopped  bool
	stopOnce sync.Once
	stopErr  error
}

func New(cfg config.Config) (*Core, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	st, err := sqlite.Open(cfg.DBPath, sqlite.ReadWrite)
	if err != nil {
		return nil, err
	}
	eng := capture.New(cfg, all.Providers(cfg.Home), st, fswatch.New())
	return &Core{
		Sessions: service.NewSessions(st),
		Control:  service.NewControl(eng),
		store:    st,
		engine:   eng,
	}, nil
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
		c.stopErr = c.store.Close()
	})
	return c.stopErr
}

// OpenReadOnly is for the CLI; it never starts capture.
func OpenReadOnly(cfg config.Config) (*service.Sessions, func() error, error) {
	st, err := sqlite.Open(cfg.DBPath, sqlite.ReadOnly)
	if err != nil {
		return nil, nil, err
	}
	return service.NewSessions(st), st.Close, nil
}
