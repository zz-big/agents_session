package capture

import (
	"context"
	"errors"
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
	ActiveWindow      time.Duration
	MaxParallelParse  int
	MaxBatchBytes     int64
}
