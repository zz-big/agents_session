package opencode

import (
	"context"
	"errors"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
)

const Agent model.Agent = "opencode"

var _ provider.Provider = (*Provider)(nil)

type Provider struct{ home string }

func New(home string) *Provider { return &Provider{home: home} }

func (*Provider) Info() provider.Info {
	return provider.Info{Agent: Agent, DisplayName: "OpenCode", ParserVersion: 1, Coverage: nothingCaptured()}
}

func nothingCaptured() provider.Coverage {
	c := provider.Coverage{}
	for _, f := range provider.Fields {
		c[f] = provider.Missing
	}
	return c
}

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

func (*Provider) DescribeProject(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	return provider.SourceProject{}, errNotImplemented
}

func (*Provider) Parse(ctx context.Context, ref model.SourceRef, cursor model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	return provider.ParseResult{}, errNotImplemented
}

var errNotImplemented = fmt.Errorf("opencode: %w", errors.ErrUnsupported)
