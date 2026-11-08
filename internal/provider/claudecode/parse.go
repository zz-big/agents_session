package claudecode

import (
	"context"
	"errors"
	"strconv"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

// Parse commits only newline-terminated records. A trailing partial record
// leaves both its offset and semantic state untouched until the next append.
func (p *Provider) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.ParseResult{}, err
	}
	source, ok := p.transcript(ref.Path)
	if !ok || source.ref != ref {
		return provider.ParseResult{}, errors.New("claudecode: invalid source")
	}
	c, ok := decode(cur, source)
	if !ok {
		return provider.ParseResult{Reset: true}, nil
	}
	var batch model.Batch
	res, err := linefile.Read(ctx, ref.Path, c.Position, lim.MaxBytes, nil, func(offset int64, line []byte) {
		r, valid := decodeRecord(line)
		if !valid {
			batch.Diagnostics = append(batch.Diagnostics, model.Diagnostic{Source: ref, Key: strconv.FormatInt(offset, 10), Message: "invalid Claude transcript record"})
			return
		}
		c.consume(r, offset, &batch)
	})
	if err != nil || res.Reset {
		return provider.ParseResult{Reset: res.Reset}, err
	}
	if res.Next == c.Position {
		return provider.ParseResult{Next: cur}, nil
	}
	for i := range batch.Diagnostics {
		batch.Diagnostics[i].Source = ref
	}
	batch.Turns = lastTurns(batch.Turns)
	c.Position = res.Next
	next, err := c.encode()
	if err != nil {
		return provider.ParseResult{}, err
	}
	return provider.ParseResult{Batch: batch, Next: next, More: res.More}, nil
}

// lastTurns keeps the final state of each turn. Every assistant record
// re-emits its turn, and a batch replaces stored turns by key, so earlier
// copies are redundant writes.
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
