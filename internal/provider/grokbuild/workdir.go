package grokbuild

import (
	"encoding/json"
	"strings"

	"asx/internal/model"
	"asx/internal/pathutil"
)

var pathKeys = []string{"path", "working_directory", "target_directory"}

func (c *checkpoint) locate(project string, blocks []block) {
	if c.Session.ParentID != nil || c.Workspace != "" {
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
			if json.Unmarshal(input[key], &path) != nil || !pathutil.IsAbs(path) {
				continue
			}
			for dir := pathutil.Clean(path); pathutil.Dir(dir) != dir; dir = pathutil.Dir(dir) {
				if encodeProject(dir) == project {
					found[dir] = true
				}
			}
		}
	}
	if len(found) != 1 {
		return
	}
	for dir := range found {
		if !c.SetCwd(dir) {
			c.Diagnose("cwd", model.DiagnosticIdentityConflict, "tool paths match the project directory name in two places")
		}
		c.Settle()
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
