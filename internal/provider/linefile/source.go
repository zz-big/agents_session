package linefile

import (
	"context"

	"asx/internal/model"
	"asx/internal/provider"
)

type Source interface {
	Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error)
	Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error)
	Catalog() (Catalog, Decoder, bool)
}

type Options struct {
	Decoder Decoder
	Catalog Catalog
}

func NewSource[T any, S interface {
	*T
	State
}](m Machine[S], opts Options) Source {
	return bound[T, S]{machine: m, opts: opts}
}

type bound[T any, S interface {
	*T
	State
}] struct {
	machine Machine[S]
	opts    Options
}

func (b bound[T, S]) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	return Parse(ctx, ref, cur, lim, b.opts.Decoder, b.machine)
}

func (b bound[T, S]) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	return Identify(ctx, ref, b.opts.Decoder, b.machine)
}

func (b bound[T, S]) Catalog() (Catalog, Decoder, bool) {
	return b.opts.Catalog, b.opts.Decoder, b.opts.Catalog.Kind != nil
}
