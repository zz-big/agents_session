package grokbuild

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"asx/internal/model"
)

func (transcripts) Identity(c *checkpoint) (model.Session, bool) {
	return c.Session, c.Session.Cwd != nil || c.Session.ParentID != nil
}

var pathKeys = []string{"path", "working_directory", "target_directory"}

func (c *checkpoint) locate(blocks []block, b *model.Batch) {
	if c.Session.ParentID != nil {
		return
	}
	found := map[string]bool{}
	for _, blk := range blocks {
		if blk.Type != "tool_use" || len(blk.Input) == 0 {
			continue
		}
		var input map[string]json.RawMessage
		if json.Unmarshal(blk.Input, &input) != nil {
			continue
		}
		for _, key := range pathKeys {
			var path string
			if json.Unmarshal(input[key], &path) != nil || !filepath.IsAbs(path) {
				continue
			}
			for dir := filepath.Clean(path); dir != "/"; dir = filepath.Dir(dir) {
				if encodeProject(dir) == c.Project {
					found[dir] = true
				}
			}
		}
	}
	if len(found) != 1 {
		return
	}
	for dir := range found {
		switch {
		case c.Session.Cwd == nil:
			c.Session.Cwd = &dir
			b.Sessions = []model.Session{c.Session}
		case *c.Session.Cwd != dir:
			b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Key: "cwd", Code: model.DiagnosticIdentityConflict, Message: "tool paths match the project directory name in two places"})
		}
	}
}

func encodeProject(dir string) string {
	return strings.Map(func(r rune) rune {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return r
		}
		return '-'
	}, strings.TrimPrefix(dir, "/"))
}
