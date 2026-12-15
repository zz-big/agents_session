package linefile

import (
	"context"
	"strconv"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
)

type Location struct {
	Ref     model.SourceRef
	Offset  int64
	decoder Decoder
}

func (l Location) LineAt(offset int64) ([]byte, error) { return lineAt(l.Ref.Path, l.decoder, offset) }

type Recording struct {
	Checkpoint
	assemble.Recorder
}

func (r *Recording) Record() *Recording { return r }

type Recorded interface {
	State
	Record() *Recording
}

type Machine[S Recorded, R any] interface {
	Start(ref model.SourceRef) (S, error)
	Resume(s S) bool
	Decode(line []byte) (rec R, kind string, err error)
	Translate(at Location, s S, rec R) error
}

func translate[S Recorded, R any](m Machine[S, R], cat Catalog, at Location, s S, line []byte) error {
	rec, kind, err := m.Decode(line)
	if err != nil {
		return err
	}
	if cat.Roles != nil {
		for _, unknown := range cat.Unknown(kind, line) {
			s.Record().Unknown(unknown)
		}
	}
	return m.Translate(at, s, rec)
}

func Parse[T any, S interface {
	*T
	Recorded
}, R any](ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits, opts Options, m Machine[S, R]) (provider.ParseResult, error) {
	var s S
	if len(cur) > 0 {
		s = S(new(T))
		if !Decode(cur, s) || s.Base().Source != ref.Path || !s.Base().Valid() || !s.Record().Consistent() || !m.Resume(s) {
			return provider.ParseResult{Reset: true}, nil
		}
	} else {
		started, err := m.Start(ref)
		if err != nil {
			return provider.ParseResult{}, err
		}
		s = started
	}
	var failed []model.Diagnostic
	res, err := Read(ctx, ref.Path, s.Base().Position, lim.MaxBytes, opts.Decoder, func(offset int64, line []byte) {
		if err := translate(m, opts.Catalog, Location{Ref: ref, Offset: offset, decoder: opts.Decoder}, s, line); err != nil {
			failed = append(failed, model.Diagnostic{Key: strconv.FormatInt(offset, 10), Code: model.DiagnosticBadRecord, Message: err.Error()})
		}
	})
	if err != nil || res.Reset {
		return provider.ParseResult{Reset: res.Reset}, err
	}
	if res.Next == s.Base().Position {
		return provider.ParseResult{Next: cur}, nil
	}
	b := s.Record().Flush()
	b.Diagnostics = append(b.Diagnostics, failed...)
	for i := range b.Diagnostics {
		b.Diagnostics[i].Source = ref
	}
	s.Base().Position = res.Next
	s.Base().Source = ref.Path
	next, err := Encode(s)
	if err != nil {
		return provider.ParseResult{}, err
	}
	return provider.ParseResult{Batch: b, Next: next, More: res.More}, nil
}
