package linefile

import (
	"context"

	"asx/internal/model"
	"asx/internal/provider"
)

type Source interface {
	Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error)
	Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error)
	Catalog(path string) (Catalog, Decoder, bool)
}

type Options struct {
	Decoder    Decoder
	DecoderFor func(path string) Decoder
	Catalog    *Catalog
}

func Bind[T any, S interface {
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

func (b bound[T, S]) decoder(path string) Decoder {
	if b.opts.DecoderFor != nil {
		return b.opts.DecoderFor(path)
	}
	return b.opts.Decoder
}

func (b bound[T, S]) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	return Parse(ctx, ref, cur, lim, b.decoder(ref.Path), b.machine)
}

func (b bound[T, S]) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	return Identify(ctx, ref, b.decoder(ref.Path), b.machine)
}

func (b bound[T, S]) Catalog(path string) (Catalog, Decoder, bool) {
	if b.opts.Catalog == nil {
		return Catalog{}, nil, false
	}
	return *b.opts.Catalog, b.decoder(path), true
}
