package capture

import (
	"context"
	"time"

	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
)

// Scope gates capture by the user's project selection. projects.Manager is
// the production implementation; the engine depends only on this interface so
// its scoped paths can be tested with a fake.
//
// Contract, as the engine relies on it:
//   - Observe sees every discovered source before any is admitted.
//   - Admit returns projects.ErrExcluded for a source outside the scope; the
//     engine then neither parses nor records errors for it.
//   - Parse, Write and Apply run under the lease. They return
//     projects.ErrExcluded once the lease is stale, and the engine drops the
//     work without advancing the cursor or recording an error. Apply returns
//     projects.ErrConflict when ownership is ambiguous; that is a source error.
//   - A lease's Shared and Generation describe shared metadata sources.
type Scope interface {
	Observe(ctx context.Context, p provider.Provider, refs []model.SourceRef) error
	Admit(ctx context.Context, p provider.Provider, ref model.SourceRef) (*projects.Lease, error)
	Parse(ctx context.Context, l *projects.Lease, p provider.Provider, cursor model.Cursor, lim provider.Limits) (provider.ParseResult, error)
	Write(l *projects.Lease, write func() error) error
	Apply(l *projects.Lease, b model.Batch, write func(model.Batch) error) error
}

var _ Scope = (*projects.Manager)(nil)

// Options are the engine's tuning parameters; zero values take safe minimums.
// Defaults live in internal/config and are mapped by the composition root.
type Options struct {
	ReconcileInterval time.Duration
	Debounce          time.Duration
	MaxParallelParse  int
	MaxBatchBytes     int64
}
