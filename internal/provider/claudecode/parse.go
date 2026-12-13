package claudecode

import (
	"errors"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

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

func (transcripts) Resume(_ model.SourceRef, c *checkpoint) bool { return c.consistent() }

var errRecord = errors.New("invalid Claude transcript record")

func (transcripts) Line(at linefile.Location, c *checkpoint, line []byte, b *model.Batch) error {
	r, kind, valid := decodeRecord(line)
	if !valid {
		return errRecord
	}
	Catalog.Check(kind, b)
	c.consume(r, at.Offset, b)
	return nil
}

func (transcripts) Identity(c *checkpoint) (model.Session, bool) {
	return c.Session, c.Session.Cwd != nil
}
