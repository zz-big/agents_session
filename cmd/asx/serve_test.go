package main

import (
	"context"
	"testing"
	"time"

	"asx/internal/config"
	"asx/internal/service"
)

type scriptedServer struct {
	steps   []service.RemoteAccess
	calls   int
	enabled bool
	started bool
	stopped bool
	done    context.CancelFunc
}

func (s *scriptedServer) Start()      { s.started = true }
func (s *scriptedServer) Stop() error { s.stopped = true; return nil }
func (s *scriptedServer) SetRemoteAccess(ctx context.Context, on bool) (service.RemoteAccess, error) {
	s.enabled = on
	return s.RemoteAccess(ctx)
}
func (s *scriptedServer) RemoteAccess(context.Context) (service.RemoteAccess, error) {
	step := s.steps[min(s.calls, len(s.steps)-1)]
	s.calls++
	if s.calls >= len(s.steps)+2 {
		s.done()
	}
	return step, nil
}

func serving(t *testing.T, s *scriptedServer) dependencies {
	t.Helper()
	d := depsFor(settings(t))
	d.tick = time.Millisecond
	d.openServer = func(config.Config) (remoteServer, error) { return s, nil }
	d.interrupt = func(ctx context.Context) (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(ctx)
		s.done = cancel
		return ctx, cancel
	}
	return d
}
