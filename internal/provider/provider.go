package provider

import (
	"context"

	"asx/internal/model"
)

type Provider interface {
	Agent() model.Agent
	ParserVersion() int
	Capabilities() Capabilities
	Detect(ctx context.Context) (Detection, error)
	WatchRoots(ctx context.Context) ([]string, error)
	Discover(ctx context.Context) ([]model.SourceRef, error)
	SourceFor(path string) (model.SourceRef, bool)
	Fingerprint(ctx context.Context, ref model.SourceRef) (model.Fingerprint, error)

	Parse(ctx context.Context, ref model.SourceRef, cursor model.Cursor, lim Limits) (ParseResult, error)
}

type Limits struct {
	MaxBytes int64
}

type ParseResult struct {
	Batch model.Batch
	Next  model.Cursor
	More  bool
	Reset bool
}

type Capabilities struct {
	Model, Tokens, GitBranch, Subagents bool
}

type Detection struct {
	Installed bool
	DataDir   string
	Version   *string
}
