package linefile

import (
	"context"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
)

func Identify[T any, S interface {
	*T
	Recorded
}, R any](ctx context.Context, ref model.SourceRef, opts Options, m Machine[S, R]) (provider.SourceProject, error) {
	s, err := m.Start(ref)
	if err != nil {
		return provider.SourceProject{}, err
	}
	rec := s.Record()
	_, err = Head(ctx, ref.Path, opts.Decoder, func(offset int64, line []byte) bool {
		_ = translate(m, opts.Catalog, Location{Ref: ref, Offset: offset, decoder: opts.Decoder}, s, line)
		rec.Flush()
		return rec.Settled
	})
	if err != nil {
		return provider.SourceProject{}, err
	}
	p := provider.SourceProject{Session: rec.Session.Key}
	if rec.Session.Cwd != nil {
		p.Cwd = *rec.Session.Cwd
	}
	if rec.Session.ParentID != nil {
		p.ParentID = *rec.Session.ParentID
	}
	if err := p.Check(ref.Agent); err != nil {
		return provider.SourceProject{}, fmt.Errorf("%w within the first %d records or %d bytes", err, headRecords, headBytes)
	}
	return p, nil
}
