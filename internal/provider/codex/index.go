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

func (sessionIndex) Start(model.SourceRef) (*indexCheckpoint, error) { return &indexCheckpoint{}, nil }

func (sessionIndex) Resume(model.SourceRef, *indexCheckpoint) bool { return true }

func (sessionIndex) Line(_ model.SourceRef, _ *indexCheckpoint, _ int64, line []byte, b *model.Batch) error {
	if !indexEntry(line, b) {
		return errIndexEntry
	}
	return nil
}

func indexEntry(line []byte, b *model.Batch) bool {
	var e struct {
		ID         string `json:"id"`
		ThreadName string `json:"thread_name"`
		UpdatedAt  string `json:"updated_at"`
	}
	if json.Unmarshal(line, &e) != nil || e.ID == "" {
		return false
	}
	if e.ThreadName != "" {
		b.Titles = append(b.Titles, model.SessionTitle{Session: model.SessionKey{Agent: Agent, NativeID: e.ID}, Title: e.ThreadName, UpdatedAt: assemble.Time(e.UpdatedAt)})
	}
	return true
}

func (sessionIndex) Identity(*indexCheckpoint) (model.Session, bool) { return model.Session{}, false }

type indexCheckpoint struct {
	linefile.Checkpoint
}
