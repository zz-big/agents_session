package kimi

import (
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	assemble.Timeline
}
