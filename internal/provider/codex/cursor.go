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
	index  bool
	offset int64
}

type toolResult struct {
	ID            string
	Turn, ItemSeq int
}

type pendingImages struct {
	Offset int64
	Images []model.Attachment
}
