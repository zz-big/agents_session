package filesource

import (
	"context"
	"fmt"
	"sort"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type Source struct {
	Mode   provider.Mode
	Parser linefile.Source
}

func (l Layout) registered(kind Kind) bool {
	_, ok := l.Sources[kind]
	return ok
}

func (l Layout) source(ref model.SourceRef) (Source, bool) {
	kind, ok := l.KindOf(ref)
	if !ok {
		return Source{}, false
	}
	return l.Sources[kind], true
}

func (l Layout) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.ParseResult{}, err
	}
	src, ok := l.source(ref)
	if !ok {
		return provider.ParseResult{}, fmt.Errorf("%s: invalid source %s: %w", l.Agent, ref.Path, provider.ErrBroken)
	}
	return src.Parser.Parse(ctx, ref, cur, lim)
}

func (l Layout) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if err := ctx.Err(); err != nil {
		return provider.SourceProject{}, err
	}
	src, ok := l.source(ref)
	if !ok || src.Mode == provider.Annotation {
		return provider.SourceProject{}, fmt.Errorf("%s: %w: not a session source: %s", l.Agent, provider.ErrProjectUnknown, ref.Path)
	}
	project, err := src.Parser.Identify(ctx, ref)
	if err != nil {
		return provider.SourceProject{}, fmt.Errorf("%s: project metadata: %w", l.Agent, err)
	}
	return project, nil
}

func (l Layout) CatalogFor(ref model.SourceRef) (linefile.Catalog, linefile.Decoder, bool) {
	src, ok := l.source(ref)
	if !ok {
		return linefile.Catalog{}, nil, false
	}
	return src.Parser.Catalog()
}

func (l Layout) CountKinds(ctx context.Context, into *linefile.Census) error {
	inv, err := l.Inventory(ctx)
	if err != nil {
		return err
	}
	return linefile.CountUnits(ctx, inv.Units, l.CatalogFor, into)
}

func (l Layout) Catalogs() []linefile.Catalog {
	kinds := make([]Kind, 0, len(l.Sources))
	for kind := range l.Sources {
		kinds = append(kinds, kind)
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })
	var out []linefile.Catalog
	for _, kind := range kinds {
		if c, _, ok := l.Sources[kind].Parser.Catalog(); ok {
			out = append(out, c)
		}
	}
	return out
}

type WholeFile func(ctx context.Context, ref model.SourceRef) (provider.ParseResult, error)

func (w WholeFile) Parse(ctx context.Context, ref model.SourceRef, _ model.Cursor, _ provider.Limits) (provider.ParseResult, error) {
	res, err := w(ctx, ref)
	assemble.NameSource(res.Batch.Diagnostics, ref)
	return res, err
}

func (WholeFile) Identify(_ context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	return provider.SourceProject{}, fmt.Errorf("%w: whole-file source %s has no project", provider.ErrProjectUnknown, ref.Path)
}

func (WholeFile) Catalog() (linefile.Catalog, linefile.Decoder, bool) {
	return linefile.Catalog{}, nil, false
}
