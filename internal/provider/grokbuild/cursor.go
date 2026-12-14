package grokbuild

import (
	"time"

	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Recording
	ContextAt *time.Time
}
