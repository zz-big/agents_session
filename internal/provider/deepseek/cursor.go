package deepseek

import (
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	assemble.Timeline
	Identity  string
	Header    bool
	Durations map[string]int64
}

func (c *checkpoint) resumes(id string) bool {
	return c.Identity == id && c.Durations != nil && c.Timeline.Resumes(id)
}
