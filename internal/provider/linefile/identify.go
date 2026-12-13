package linefile

import (
	"context"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
)

func Identify[T any, S interface {
	*T
	State
}](ctx context.Context, ref model.SourceRef, dec Decoder, m Machine[S]) (provider.SourceProject, error) {
	s, err := m.Start(ref)
	if err != nil {
		return provider.SourceProject{}, err
	}
	_, err = Head(ctx, ref.Path, dec, func(offset int64, line []byte) bool {
		var discard model.Batch
		_ = m.Line(Location{Ref: ref, Offset: offset, decoder: dec}, s, line, &discard)
		_, final := m.Identity(s)
		return final
	})
	if err != nil {
		return provider.SourceProject{}, err
	}
	session, _ := m.Identity(s)
	p := provider.SourceProject{Session: session.Key}
	if session.Cwd != nil {
		p.Cwd = *session.Cwd
	}
	if session.ParentID != nil {
		p.ParentID = *session.ParentID
	}
	if err := p.Check(ref.Agent); err != nil {
		return provider.SourceProject{}, fmt.Errorf("%w within the first %d records or %d bytes", err, headRecords, headBytes)
	}
	return p, nil
}
