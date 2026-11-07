// Package provider defines the agent adapter interface. The behavior contract
// is executable: providertest.RunFile.
package provider

import (
	"context"

	"asx/internal/model"
)

// Provider parses one agent's data into the model. Read-only.
type Provider interface {
	Agent() model.Agent
	ParserVersion() int // bump on parsing changes; the engine then rebuilds
	Capabilities() Capabilities
	Detect(ctx context.Context) (Detection, error) // not installed is not an error
	WatchRoots(ctx context.Context) ([]string, error)
	Discover(ctx context.Context) ([]model.SourceRef, error)
	SourceFor(path string) (model.SourceRef, bool)
	Fingerprint(ctx context.Context, ref model.SourceRef) (model.Fingerprint, error)

	// Parse reads one batch of complete records from cursor (nil = start).
	// An error means temporarily unreadable; the caller retries later.
	Parse(ctx context.Context, ref model.SourceRef, cursor model.Cursor, lim Limits) (ParseResult, error)
}

type Limits struct {
	MaxBytes int64 // soft cap per batch, at least one record; <= 0 = none
}

type ParseResult struct {
	Batch model.Batch
	Next  model.Cursor
	More  bool // more complete records remain; call again with Next
	Reset bool // cursor no longer fits the source; nothing else is set
}

type Capabilities struct {
	Model, Tokens, GitBranch, Subagents bool
}

type Detection struct {
	Installed bool
	DataDir   string
	Version   *string
}
