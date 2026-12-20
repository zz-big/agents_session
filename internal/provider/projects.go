package provider

import (
	"errors"
	"fmt"

	"asx/internal/model"
	"asx/internal/pathutil"
)

var ErrProjectUnknown = errors.New("provider: project unknown")

type SourceProject struct {
	Session  model.SessionKey
	Cwd      string
	ParentID string
}

func (p SourceProject) Check(agent model.Agent) error {
	switch {
	case p.Session.NativeID == "" || p.Session.Agent != agent:
		return fmt.Errorf("%w: no session key of %s", ErrProjectUnknown, agent)
	case p.Cwd == "" && p.ParentID == "":
		return fmt.Errorf("%w: neither cwd nor parent session", ErrProjectUnknown)
	case p.Cwd != "" && !pathutil.IsAbs(p.Cwd):
		return fmt.Errorf("%w: relative cwd %q", ErrProjectUnknown, p.Cwd)
	}
	return nil
}
