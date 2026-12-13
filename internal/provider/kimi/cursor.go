package kimi

import (
	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	Identity string
	Session  model.Session
	Turns    int
	Ended    bool
	Current  *assemble.Turn
}

func (c *checkpoint) resumes(s sessionPath) bool {
	if c.Identity != s.id || c.Session.Key.NativeID != s.id || c.Turns < 0 {
		return false
	}
	if c.Current == nil {
		return c.Turns == 0
	}
	return c.Current.Turn.Seq == c.Turns-1 && c.Current.NextItem >= 0 && c.Current.Pending != nil
}
