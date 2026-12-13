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

func (*Provider) Inventory(ctx context.Context) (provider.Inventory, error) {
	return provider.Inventory{}, errNotImplemented
}

func (*Provider) Route(path string) provider.Route { return provider.Route{} }

func (*Provider) Stat(ctx context.Context, ref model.SourceRef) (provider.Unit, error) {
	return provider.Unit{}, errNotImplemented
}

func (*Provider) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	return provider.SourceProject{}, errNotImplemented
}

func (*Provider) Parse(ctx context.Context, ref model.SourceRef, cursor model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	return provider.ParseResult{}, errNotImplemented
}

var errNotImplemented = fmt.Errorf("opencode: %w", errors.ErrUnsupported)
