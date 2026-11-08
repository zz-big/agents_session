// Package all lists enabled providers; register one only once implemented.
package all

import (
	"asx/internal/provider"
	"asx/internal/provider/claudecode"
	"asx/internal/provider/codex"
)

func Providers(home string) []provider.Provider {
	return []provider.Provider{
		codex.New(home),
		claudecode.New(home),
	}
}
