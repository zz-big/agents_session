package codex

import (
	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	Session          model.Session
	Turns            assemble.Turns
	LastReasoning    *model.Item
	PrevTotal        *tokens
	PerResponseUsage bool
	OwnHeader        bool
	PendingImagesAt  *int64
	RecentResults    []toolResult
	Seen             seenItems `json:",omitempty"`

	pendingImages []model.Attachment
}

type toolResult struct {
	ID            string
	Turn, ItemSeq int
}
