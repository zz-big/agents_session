package grokbuild

import (
	"time"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	Identity string
	Project  string
	Session  model.Session
	Turns    int
	Ended    bool
	Current  *assemble.Turn
	Pending  *time.Time
}

func (c *checkpoint) resumes(source transcriptPath) bool {
	if c.Identity != source.id || c.Project != source.project || c.Session.Key.NativeID != source.id || c.Turns < 0 {
		return false
	}
	if (c.Session.ParentID == nil) != (source.parent == nil) || (source.parent != nil && *c.Session.ParentID != *source.parent) {
		return false
	}
	if c.Current == nil {
		return c.Turns == 0
	}
	return c.Current.Turn.Seq == c.Turns-1 && c.Current.NextItem >= 0
}
