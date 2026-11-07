package testkit

import (
	"context"
	"sync"

	"asx/internal/model"
	"asx/internal/store"
)

// Store wraps a store.Store so tests can park Apply (Gate) and inject
// failures. Like a real store, a context cancelled while parked fails the
// write, so a caller that commits with a cancellable context is caught.
type Store struct {
	store.Store
	Gate *Gate

	mu        sync.Mutex
	fail      error
	commits   int
	parkAfter int
}

func NewStore(s store.Store) *Store { return &Store{Store: s, Gate: NewGate()} }

// SetFail makes Apply return err without writing; nil clears it.
func (s *Store) SetFail(err error) { s.mu.Lock(); s.fail = err; s.mu.Unlock() }

// SetParkAfter closes Gate once, when n commits have succeeded, so the next
// Apply parks before writing: a deterministic "partly committed" point.
// Concurrent callers may commit a few more first; at least n are in.
func (s *Store) SetParkAfter(n int) { s.mu.Lock(); s.parkAfter = n; s.mu.Unlock() }

// Applies counts successful commits to the wrapped store.
func (s *Store) Applies() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.commits
}

func (s *Store) Apply(ctx context.Context, st store.SourceState, b model.Batch) error {
	s.mu.Lock()
	if s.parkAfter > 0 && s.commits >= s.parkAfter {
		s.Gate.Close()
		s.parkAfter = 0 // one-shot: after Open, later calls pass
	}
	s.mu.Unlock()
	if err := s.Gate.Wait(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	fail := s.fail
	s.mu.Unlock()
	if fail != nil {
		return fail
	}
	if err := s.Store.Apply(ctx, st, b); err != nil {
		return err
	}
	s.mu.Lock()
	s.commits++
	s.mu.Unlock()
	return nil
}
