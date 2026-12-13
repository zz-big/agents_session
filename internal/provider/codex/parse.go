package codex

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type rollouts struct{ decoder linefile.Decoder }

type place struct {
	ref     model.SourceRef
	decoder linefile.Decoder
	offset  int64
}

func (rollouts) Start(model.SourceRef) (*checkpoint, error) {
	return &checkpoint{Turns: assemble.NewTurns()}, nil
}

func (rollouts) Resume(_ model.SourceRef, c *checkpoint) bool { return c.Turns.Consistent() }

var errRollout = errors.New("invalid rollout record")

func (m rollouts) Line(ref model.SourceRef, c *checkpoint, offset int64, line []byte, b *model.Batch) error {
	var r record
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return errRollout
	}
	o := obj(r.Payload)
	Catalog.Check(kindOf(r.Type, o), b)
	c.consume(place{ref: ref, decoder: m.decoder, offset: offset}, r, o, b)
	return nil
}

var threadID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

func rolloutID(path string) string {
	ids := threadID.FindAllString(filepath.Base(path), -1)
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}

func (rollouts) Identity(c *checkpoint) (model.Session, bool) { return c.Session, c.OwnHeader }
