package provider

import (
	"errors"

	"asx/internal/model"
)

var ErrProjectUnknown = errors.New("provider: project unknown")

type SourceProject struct {
	Session  model.SessionKey
	Cwd      string
	ParentID string
}
