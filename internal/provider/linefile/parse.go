package linefile

import (
	"context"
	"io"
	"strconv"

	"asx/internal/model"
	"asx/internal/provider"
	"github.com/klauspost/compress/zstd"
)

type Checkpoint struct {
	Position
	Source string
}

func (c *Checkpoint) Base() *Checkpoint { return c }

type State interface {
	Base() *Checkpoint
}

type Machine[S State] interface {
	Start(ref model.SourceRef) (S, error)
	Resume(ref model.SourceRef, s S) bool
	Line(ref model.SourceRef, s S, offset int64, line []byte, b *model.Batch) error
	Identity(s S) (session model.Session, final bool)
}

type Finisher[S State] interface {
	Finish(ref model.SourceRef, s S, b *model.Batch)
}

func Parse[T any, S interface {
	*T
	State
}](ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits, dec Decoder, m Machine[S]) (provider.ParseResult, error) {
	s, err := m.Start(ref)
	if err != nil {
		return provider.ParseResult{}, err
	}
	if len(cur) > 0 {
		resumed := S(new(T))
		if !Decode(cur, resumed) || resumed.Base().Source != ref.Path || !resumed.Base().Valid() || !m.Resume(ref, resumed) {
			return provider.ParseResult{Reset: true}, nil
		}
		s = resumed
	}
	var b model.Batch
	res, err := Read(ctx, ref.Path, s.Base().Position, lim.MaxBytes, dec, func(offset int64, line []byte) {
		if err := m.Line(ref, s, offset, line, &b); err != nil {
			b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: strconv.FormatInt(offset, 10), Code: model.DiagnosticBadRecord, Message: err.Error()})
		}
	})
	if err != nil || res.Reset {
		return provider.ParseResult{Reset: res.Reset}, err
	}
	if res.Next == s.Base().Position {
		return provider.ParseResult{Next: cur}, nil
	}
	if f, ok := m.(Finisher[S]); ok {
		f.Finish(ref, s, &b)
	}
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

func Zstd(r io.Reader) (io.Reader, func(), error) {
	d, err := zstd.NewReader(r, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(128<<20))
	if err != nil {
		return nil, nil, err
	}
	return d, d.Close, nil
}
