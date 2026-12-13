package testkit

import (
	"context"
	"sync"

	"asx/internal/model"
	"asx/internal/store"
)

type Store struct {
	store.Store
	Gate *Gate

	mu        sync.Mutex
	fail      error
	commits   int
	parkAfter int
}

func NewStore(s store.Store) *Store { return &Store{Store: s, Gate: NewGate()} }

func (s *Store) SetFail(err error) { s.mu.Lock(); s.fail = err; s.mu.Unlock() }

func (s *Store) SetParkAfter(n int) { s.mu.Lock(); s.parkAfter = n; s.mu.Unlock() }

func (s *Store) Applies() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.commits
}

func (s *Store) Apply(ctx context.Context, st store.SourceState, b model.Batch) error {
	s.mu.Lock()
	if s.parkAfter > 0 && s.commits >= s.parkAfter {
		s.Gate.Close()
		s.parkAfter = 0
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
