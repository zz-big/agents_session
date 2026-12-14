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
	PendingImagesAt  *int64
	RecentResults    []toolResult
	Done             seenItems `json:",omitempty"`

	pendingImages []model.Attachment
}

type reasoning struct {
	Turn, Item int
	Text       string
	At         *time.Time
}

type toolResult struct {
	ID            string
	Turn, ItemSeq int
}
