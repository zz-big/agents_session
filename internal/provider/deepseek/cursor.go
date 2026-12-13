package deepseek

import (
	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	Identity  string
	Session   model.Session
	Header    bool
	Turns     int
	Ended     bool
	Current   *assemble.Turn
	Durations map[string]int64
}

func (c *checkpoint) resumes(id string) bool {
	if c.Identity != id || c.Session.Key.NativeID != id || c.Turns < 0 || c.Durations == nil {
		return false
	}
	if c.Current == nil {
		return c.Turns == 0
	}
	return c.Current.Turn.Seq == c.Turns-1 && c.Current.NextItem >= 0 && c.Current.Pending != nil
}
