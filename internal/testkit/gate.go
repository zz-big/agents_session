package testkit

import (
	"context"
	"sync"
	"testing"
	"time"
)

type Gate struct {
	mu      sync.Mutex
	open    chan struct{}
	arrived chan struct{}
}

func NewGate() *Gate {
	g := &Gate{arrived: make(chan struct{}, 1024)}
	g.open = make(chan struct{})
	close(g.open)
	return g
}

func (g *Gate) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-g.open:
		g.open = make(chan struct{})
	default:
	}
}

func (g *Gate) Open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-g.open:
	default:
		close(g.open)
	}
}

func (g *Gate) Arrived() <-chan struct{} { return g.arrived }

func (g *Gate) Wait(ctx context.Context) error {
	g.mu.Lock()
	open := g.open
	g.mu.Unlock()
	select {
	case <-open:
		return nil
	default:
	}
	select {
	case g.arrived <- struct{}{}:
	case <-open:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-open:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g *Gate) AwaitArrival(t testing.TB, d time.Duration) {
	t.Helper()
	Recv(t, g.arrived, d)
}

func Recv[T any](t testing.TB, ch <-chan T, d time.Duration) T {
	t.Helper()
	var zero T
	select {
	case v, ok := <-ch:
		if !ok {
			t.Fatal("channel closed without a value")
			return zero
		}
		return v
	case <-time.After(d):
		t.Fatalf("timed out after %v", d)
		return zero
	}
}

func Closed[T any](t testing.TB, ch <-chan T, d time.Duration) {
	t.Helper()
	timeout := time.After(d)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-timeout:
			t.Fatalf("channel not closed after %v", d)
			return
		}
	}
}
