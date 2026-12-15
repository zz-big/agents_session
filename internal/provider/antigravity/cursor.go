package antigravity

import "asx/internal/provider/linefile"

type checkpoint struct {
	linefile.Recording
	Summary string
	Calls   []string `json:",omitempty"`
}
