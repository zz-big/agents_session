package testkit

import (
	"context"
	"sync"
	"testing"
	"time"
)

// Gate parks callers at a known point so tests control timing without sleeps.
// While closed, Wait reports arrival on Arrived and blocks until Open or ctx done.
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

// Close makes subsequent Wait calls block.
func (g *Gate) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-g.open:
		g.open = make(chan struct{})
	default:
	}
}

// Open releases all current and future waiters.
func (g *Gate) Open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-g.open:
	default:
		close(g.open)
	}
}

// Arrived receives one value per Wait call made while the gate was closed.
// Tests should use AwaitArrival, which has a deadline.
func (g *Gate) Arrived() <-chan struct{} { return g.arrived }

// Wait returns ctx.Err() if ctx ends while parked.
func (g *Gate) Wait(ctx context.Context) error {
	g.mu.Lock()
	open := g.open
	g.mu.Unlock()
	select {
	case <-open:
		return nil
	default:
	}
	// Delivering the arrival must not block release.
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

// AwaitArrival fails the test if no caller parks within d. Prefer it to
// reading Arrived directly so a regression fails fast instead of hanging.
func (g *Gate) AwaitArrival(t testing.TB, d time.Duration) {
	t.Helper()
	Recv(t, g.arrived, d)
}

// Recv receives one value from ch, failing the test if ch is closed or
// nothing arrives within d. Use Closed for close-only done signals.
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

// Closed waits for ch to be closed (a done signal) or fails the test after d.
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
