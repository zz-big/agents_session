// Package claudecode is the Claude Code adapter. Format notes: docs/provider.md.
package claudecode

import (
	"context"
	"errors"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
)

const Agent model.Agent = "claudecode"

var _ provider.Provider = (*Provider)(nil)

type Provider struct{ home string }

func New(home string) *Provider { return &Provider{home: home} }

func (*Provider) Agent() model.Agent { return Agent }

func (*Provider) ParserVersion() int { return 1 }

func (*Provider) Capabilities() provider.Capabilities { return provider.Capabilities{} } // TODO: declare actual capabilities

func (*Provider) Detect(ctx context.Context) (provider.Detection, error) {
	return provider.Detection{}, errNotImplemented
}

func (*Provider) WatchRoots(ctx context.Context) ([]string, error) { return nil, errNotImplemented }

func (*Provider) Discover(ctx context.Context) ([]model.SourceRef, error) {
	return nil, errNotImplemented
}

func (*Provider) SourceFor(path string) (model.SourceRef, bool) { return model.SourceRef{}, false }

func (*Provider) Fingerprint(ctx context.Context, ref model.SourceRef) (model.Fingerprint, error) {
	return model.Fingerprint{}, errNotImplemented
}

func (*Provider) Parse(ctx context.Context, ref model.SourceRef, cursor model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	return provider.ParseResult{}, errNotImplemented
}

var errNotImplemented = fmt.Errorf("claudecode: %w", errors.ErrUnsupported) // TODO: remove once implemented
