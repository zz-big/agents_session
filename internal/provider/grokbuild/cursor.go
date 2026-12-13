package grokbuild

import (
	"time"

	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	assemble.Timeline
	Identity string
	Project  string
	Pending  *time.Time
}

func (c *checkpoint) resumes(source transcriptPath) bool {
	if c.Identity != source.id || c.Project != source.project {
		return false
	}
	if (c.Session.ParentID == nil) != (source.parent == nil) || (source.parent != nil && *c.Session.ParentID != *source.parent) {
		return false
	}
	return c.Timeline.Resumes(source.id)
}
