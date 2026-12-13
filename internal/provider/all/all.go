package all

import (
	"asx/internal/provider"
	"asx/internal/provider/claudecode"
	"asx/internal/provider/codex"
)

func Providers(home string) []provider.Provider {
	return []provider.Provider{
		guard(codex.New(home)),
		guard(claudecode.New(home)),
	}
}
