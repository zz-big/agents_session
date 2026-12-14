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

type rollouts struct{}

func (rollouts) Start(model.SourceRef) (*checkpoint, error) {
	return &checkpoint{Recording: linefile.Recording{Recorder: assemble.NewRecorder(model.SessionKey{Agent: Agent})}}, nil
}

func (rollouts) Resume(*checkpoint) bool { return true }

var errRollout = errors.New("invalid rollout record")

type rolloutLine struct {
	record record
	object object
}

func (rollouts) Decode(line []byte) (rolloutLine, string, error) {
	var r record
	if json.Unmarshal(line, &r) != nil || r.Type == "" {
		return rolloutLine{}, "", errRollout
	}
	o := obj(r.Payload)
	return rolloutLine{r, o}, kindOf(r.Type, o), nil
}

func (rollouts) Translate(at linefile.Location, c *checkpoint, l rolloutLine) error {
	c.consume(at, l.record, l.object)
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
