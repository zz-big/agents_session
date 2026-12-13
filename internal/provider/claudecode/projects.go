package claudecode

import (
	"asx/internal/model"
)

func (transcripts) Identity(c *checkpoint) (model.Session, bool) {
	return c.Session, c.Session.Cwd != nil
}
