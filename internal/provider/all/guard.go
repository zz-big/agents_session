package all

import (
	"context"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

type guarded struct{ p provider.Provider }

type guardedCatalog struct {
	guarded
	c linefile.Cataloged
}

func guard(p provider.Provider) provider.Provider {
	if c, ok := p.(linefile.Cataloged); ok {
		return guardedCatalog{guarded{p}, c}
	}
	return guarded{p}
}

func (g guardedCatalog) Catalogs() []linefile.Catalog { return g.c.Catalogs() }

func (g guardedCatalog) CatalogFor(ref model.SourceRef) (linefile.Catalog, linefile.Decoder, bool) {
	return g.c.CatalogFor(ref)
}

func (g guarded) contain(method string, err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("%s: %s panicked: %v: %w", g.p.Info().Agent, method, r, provider.ErrBroken)
	}
}

func (g guarded) Info() provider.Info { return g.p.Info() }

func (g guarded) SourceFor(path string) (model.SourceRef, bool) { return g.p.SourceFor(path) }

func (g guarded) Detect(ctx context.Context) (d provider.Detection, err error) {
	defer g.contain("Detect", &err)
	return g.p.Detect(ctx)
}

func (g guarded) WatchRoots(ctx context.Context) (roots []string, err error) {
	defer g.contain("WatchRoots", &err)
	return g.p.WatchRoots(ctx)
}

func (g guarded) Discover(ctx context.Context) (refs []model.SourceRef, err error) {
	defer g.contain("Discover", &err)
	return g.p.Discover(ctx)
}

func (g guarded) Fingerprint(ctx context.Context, ref model.SourceRef) (fp model.Fingerprint, err error) {
	defer g.contain("Fingerprint", &err)
	return g.p.Fingerprint(ctx, ref)
}

func (g guarded) DescribeProject(ctx context.Context, ref model.SourceRef) (sp provider.SourceProject, err error) {
	defer g.contain("DescribeProject", &err)
	return g.p.DescribeProject(ctx, ref)
}

func (g guarded) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (res provider.ParseResult, err error) {
	defer g.contain("Parse", &err)
	return g.p.Parse(ctx, ref, cur, lim)
}
