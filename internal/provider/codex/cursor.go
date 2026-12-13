package codex

import (
	"asx/internal/model"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	linefile.Checkpoint
	Session       model.Session
	CurrentTurn   string
	TurnStates    map[string]*turnState
	LastReasoning *model.Item
	PrevTotal     *tokens
	Records       bool
	OwnHeader     bool

	Pending       *pendingImages
	RecentResults []toolResult

	fileID string
	offset int64
}

type indexCheckpoint struct {
	linefile.Checkpoint
}

type toolResult struct {
	ID            string
	Turn, ItemSeq int
}

type pendingImages struct {
	Offset int64
	Images []model.Attachment
}
