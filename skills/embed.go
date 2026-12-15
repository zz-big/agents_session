package skills

import (
	_ "embed"
	"regexp"
)

//go:embed asx/SKILL.md
var asx []byte

var (
	ownName     = regexp.MustCompile(`\basx\b`)
	description = regexp.MustCompile(`(?m)^description: .*$`)
)

func For(name string) []byte {
	if name == "asx" {
		return append([]byte(nil), asx...)
	}
	out := ownName.ReplaceAllLiteral(asx, []byte(name))
	return description.ReplaceAllLiteral(out, []byte("description: Development build of asx with its own database. Use only when the user names "+name+"; for anything else use the asx skill."))
}
