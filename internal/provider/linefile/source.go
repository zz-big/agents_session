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
	Recorded
}, R any](m Machine[S, R], opts Options) Source {
	opts.Catalog.Kind = func(line []byte) (string, bool) {
		_, kind, err := m.Decode(line)
		return kind, err == nil
	}
	return bound[T, S, R]{machine: m, opts: opts}
}

type bound[T any, S interface {
	*T
	Recorded
}, R any] struct {
	machine Machine[S, R]
	opts    Options
}

func (b bound[T, S, R]) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	return Parse[T](ctx, ref, cur, lim, b.opts, b.machine)
}

func (b bound[T, S, R]) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	return Identify[T](ctx, ref, b.opts, b.machine)
}

func (b bound[T, S, R]) Catalog() (Catalog, Decoder, bool) {
	return b.opts.Catalog, b.opts.Decoder, b.opts.Catalog.Roles != nil
}
