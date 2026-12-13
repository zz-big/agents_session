package provider

import (
	"context"
	"errors"

	"asx/internal/model"
)

var ErrBroken = errors.New("provider: source broken")

type Identity interface {
	Info() Info
}

type Locator interface {
	Detect(ctx context.Context) (Detection, error)
	WatchRoots(ctx context.Context) ([]string, error)
	Discover(ctx context.Context) ([]model.SourceRef, error)
	SourceFor(path string) (model.SourceRef, bool)
}

type Changes interface {
	Fingerprint(ctx context.Context, ref model.SourceRef) (model.Fingerprint, error)
}

type Owner interface {
	DescribeProject(ctx context.Context, ref model.SourceRef) (SourceProject, error)
}

type Parser interface {
	Parse(ctx context.Context, ref model.SourceRef, cursor model.Cursor, lim Limits) (ParseResult, error)
}

type Provider interface {
	Identity
	Locator
	Changes
	Owner
	Parser
}

type Info struct {
	Agent         model.Agent
	DisplayName   string
	ParserVersion int
	Capabilities  Capabilities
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
