package claudecode

import (
	"context"
	"fmt"
	"strconv"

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

func (transcripts) Line(ref model.SourceRef, c *checkpoint, offset int64, line []byte, b *model.Batch) {
	r, valid := decodeRecord(line)
	if !valid {
		b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: strconv.FormatInt(offset, 10), Message: "invalid Claude transcript record"})
		return
	}
	c.consume(r, offset, b)
}

func (transcripts) Finish(ref model.SourceRef, _ *checkpoint, b *model.Batch) {
	for i := range b.Diagnostics {
		b.Diagnostics[i].Source = ref
	}
	b.Turns = lastTurns(b.Turns)
}

func lastTurns(turns []model.Turn) []model.Turn {
	last := make(map[int]int, len(turns))
	for i, t := range turns {
		last[t.Seq] = i
	}
	out := turns[:0]
	for i, t := range turns {
		if last[t.Seq] == i {
			out = append(out, t)
		}
	}
	return out
}
