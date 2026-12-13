package provider

import (
	"errors"

	"asx/internal/model"
)

var ErrProjectUnknown = errors.New("provider: project unknown")

type ProjectSourceKind string

const (
	ProjectSession  ProjectSourceKind = "session"
	ProjectMetadata ProjectSourceKind = "metadata"
)

type SourceProject struct {
	Kind     ProjectSourceKind
	Session  model.SessionKey
	Cwd      string
	ParentID string
}
