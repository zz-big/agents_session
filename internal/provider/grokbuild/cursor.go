package grokbuild

import (
	"time"

	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	assemble.Timeline
	ContextAt *time.Time
}
