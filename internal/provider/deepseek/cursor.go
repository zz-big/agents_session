package deepseek

import (
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	assemble.Timeline
	Header    bool
	Durations map[string]int64
}

func (c *checkpoint) consistent() bool { return c.Durations != nil && c.Timeline.Consistent() }
