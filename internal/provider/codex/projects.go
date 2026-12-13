package codex

import (
	"asx/internal/model"
)

func (rollouts) Identity(c *checkpoint) (model.Session, bool) { return c.Session, c.OwnHeader }

func (sessionIndex) Identity(*indexCheckpoint) (model.Session, bool) { return model.Session{}, false }
