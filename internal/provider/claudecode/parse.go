package claudecode

import (
	"context"
	"errors"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

func (p *Provider) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.ParseResult{}, err
	}
	return linefile.Parse(ctx, ref, cur, lim, nil, transcripts{p})
}

type transcripts struct{ p *Provider }

func (t transcripts) source(ref model.SourceRef) (transcriptPath, bool) {
	source, ok := t.p.transcript(ref.Path)
	return source, ok && source.ref == ref
}

func (t transcripts) Start(ref model.SourceRef) (*checkpoint, error) {
	source, ok := t.source(ref)
	if !ok {
		return nil, fmt.Errorf("claudecode: invalid source %s: %w", ref.Path, provider.ErrBroken)
	}
	return newCheckpoint(source), nil
}

func (t transcripts) Resume(ref model.SourceRef, c *checkpoint) bool {
	source, ok := t.source(ref)
	return ok && c.resumes(source)
}

var errRecord = errors.New("invalid Claude transcript record")

func (transcripts) Line(_ model.SourceRef, c *checkpoint, offset int64, line []byte, b *model.Batch) error {
	r, kind, valid := decodeRecord(line)
	if !valid {
		return errRecord
	}
	Catalog.Report(kind, b)
	c.consume(r, offset, b)
	return nil
}
