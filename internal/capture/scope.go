package capture

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
)

var ErrConflict = errors.New("capture: batch conflicts with source ownership")

type Scope interface {
	Observe(ctx context.Context, p provider.Provider, units []provider.Unit) error
	Admit(ctx context.Context, p provider.Provider, u provider.Unit) error
	Commit(ref model.SourceRef, write func(projects.Grant) error) error
	Generation() uint64
}

var _ Scope = (*projects.Manager)(nil)

type Options struct {
	ReconcileInterval time.Duration
	Debounce          time.Duration
	MaxParallelParse  int
	MaxBatchBytes     int64
}

type identity struct {
	fingerprint model.Fingerprint
	project     provider.SourceProject
	err         error
}

type unscoped struct {
	mu         sync.Mutex
	identities map[model.SourceRef]identity
}

func newUnscoped() *unscoped { return &unscoped{identities: make(map[model.SourceRef]identity)} }

func (*unscoped) Observe(context.Context, provider.Provider, []provider.Unit) error { return nil }

func (u *unscoped) Admit(ctx context.Context, p provider.Provider, unit provider.Unit) error {
	if !unit.Mode.Session() {
		return nil
	}
	u.mu.Lock()
	known, ok := u.identities[unit.Ref]
	u.mu.Unlock()
	if ok && known.fingerprint == unit.Fingerprint {
		return known.err
	}
	project, err := p.Identify(ctx, unit.Ref)
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	known = identity{fingerprint: unit.Fingerprint, project: project}
	if err != nil {
		known = identity{fingerprint: unit.Fingerprint, err: fmt.Errorf("%w: %w", ErrConflict, err)}
	}
	u.mu.Lock()
	u.identities[unit.Ref] = known
	u.mu.Unlock()
	return known.err
}

func (u *unscoped) Commit(ref model.SourceRef, write func(projects.Grant) error) error {
	u.mu.Lock()
	project := u.identities[ref].project
	u.mu.Unlock()
	return write(projects.Grant{Project: project, Covers: func(model.SessionKey) bool { return true }})
}

func (*unscoped) Generation() uint64 { return 1 }
