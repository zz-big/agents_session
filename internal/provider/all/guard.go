package all

import (
	"context"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

type guarded struct{ p provider.Provider }

type guardedCounted struct {
	guarded
	c linefile.Counted
}

func (g guardedCounted) Catalogs() []linefile.Catalog { return g.c.Catalogs() }

func (g guardedCounted) CountKinds(ctx context.Context, into *linefile.Census) (err error) {
	defer g.contain("CountKinds", &err)
	return g.c.CountKinds(ctx, into)
}

func guard(p provider.Provider) provider.Provider {
	if c, ok := p.(linefile.Counted); ok {
		return guardedCounted{guarded{p}, c}
	}
	return guarded{p}
}

func (g guarded) contain(method string, err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("%s: %s panicked: %v: %w", g.p.Info().Agent, method, r, provider.ErrBroken)
	}
}

func (g guarded) Info() provider.Info { return g.p.Info() }

func (g guarded) Route(path string) provider.Route { return g.p.Route(path) }

func (g guarded) Detect(ctx context.Context) (d provider.Detection, err error) {
	defer g.contain("Detect", &err)
	return g.p.Detect(ctx)
}

func (g guarded) Inventory(ctx context.Context) (inv provider.Inventory, err error) {
	defer g.contain("Inventory", &err)
	return g.p.Inventory(ctx)
}

func (g guarded) Stat(ctx context.Context, ref model.SourceRef) (u provider.Unit, err error) {
	defer g.contain("Stat", &err)
	return g.p.Stat(ctx, ref)
}

func (g guarded) Identify(ctx context.Context, ref model.SourceRef) (sp provider.SourceProject, err error) {
	defer g.contain("Identify", &err)
	return g.p.Identify(ctx, ref)
}

func (g guarded) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (res provider.ParseResult, err error) {
	defer g.contain("Parse", &err)
	return g.p.Parse(ctx, ref, cur, lim)
}
