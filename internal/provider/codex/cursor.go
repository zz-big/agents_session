package codex

import (
	"time"

	"asx/internal/model"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Recording
	LastReasoning    *reasoning
	PrevTotal        *tokens
	PerResponseUsage bool
	HistoryStart     *int64
	InheritedBefore  int64
	PendingImagesAt  *int64
	RecentResults    []toolResult
	OutputImages     outputImages
	Done             seenItems `json:",omitempty"`

	pendingImages []model.Attachment
}

type reasoning struct {
	Turn, Item int
	Text       string
	At         *time.Time
}

type outputImages struct {
	View  *toolResult
	Items int
}

type toolResult struct {
	ID            string
	Turn, ItemSeq int
}
