package deepseek

import "asx/internal/provider/linefile"

type checkpoint struct {
	linefile.Recording
	Durations map[string]int64
}
