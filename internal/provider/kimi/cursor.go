package kimi

import (
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	assemble.Timeline
	Identity string
}

func (c *checkpoint) resumes(s sessionPath) bool {
	return c.Identity == s.id && c.Timeline.Resumes(s.id)
}
