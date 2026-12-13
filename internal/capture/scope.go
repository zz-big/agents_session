package capture

import (
	"context"
	"time"

	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/provider"
)

type Scope interface {
	Observe(ctx context.Context, p provider.Provider, refs []model.SourceRef) error
	Admit(ctx context.Context, p provider.Provider, ref model.SourceRef) (*projects.Lease, error)
	Parse(ctx context.Context, l *projects.Lease, p provider.Provider, cursor model.Cursor, lim provider.Limits) (provider.ParseResult, error)
	Write(l *projects.Lease, write func() error) error
	Apply(l *projects.Lease, b model.Batch, write func(model.Batch) error) error
}

var _ Scope = (*projects.Manager)(nil)

type Options struct {
	ReconcileInterval time.Duration
	Debounce          time.Duration
	MaxParallelParse  int
	MaxBatchBytes     int64
}
