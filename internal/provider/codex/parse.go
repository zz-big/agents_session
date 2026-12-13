package codex

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"

	"asx/internal/model"
)

type rollouts struct{}

func (rollouts) Start(ref model.SourceRef) (*checkpoint, error) {
	c := &checkpoint{}
	c.bind(ref)
	return c, nil
}

func (rollouts) Resume(ref model.SourceRef, c *checkpoint) bool {
	for _, turn := range c.TurnStates {
		if turn == nil || turn.NextItem < 0 || turn.Turn.Seq < 0 {
			return false
		}
	}
	c.bind(ref)
	return true
}

func (c *checkpoint) bind(ref model.SourceRef) {
	c.fileID = rolloutID(ref.Path)
}

var errRollout = errors.New("invalid rollout record")

func (rollouts) Line(_ model.SourceRef, c *checkpoint, offset int64, line []byte, b *model.Batch) error {
	var r record
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return errRollout
	}
	o := obj(r.Payload)
	Catalog.Report(kindOf(r.Type, o), b)
	c.offset = offset
	c.consume(r, o, b)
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
