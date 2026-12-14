package codex

import (
	"encoding/json"
	"errors"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

var errIndexEntry = errors.New("invalid session index entry")

type sessionIndex struct{}

type indexEntry struct {
	ID         string `json:"id"`
	ThreadName string `json:"thread_name"`
}

func (sessionIndex) Start(model.SourceRef) (*indexCheckpoint, error) {
	return &indexCheckpoint{linefile.Recording{Recorder: assemble.NewRecorder(model.SessionKey{Agent: Agent})}}, nil
}

func (sessionIndex) Resume(*indexCheckpoint) bool { return true }

func (sessionIndex) Decode(line []byte) (indexEntry, string, error) {
	var e indexEntry
	if json.Unmarshal(line, &e) != nil || e.ID == "" {
		return indexEntry{}, "", errIndexEntry
	}
	return e, "entry", nil
}

func (sessionIndex) Translate(_ linefile.Location, c *indexCheckpoint, e indexEntry) error {
	if e.ThreadName != "" {
		c.TitleOf(e.ID, e.ThreadName)
	}
	return nil
}

type indexCheckpoint struct {
	linefile.Recording
}
