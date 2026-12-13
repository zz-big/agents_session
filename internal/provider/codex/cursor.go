package codex

import (
	"asx/internal/model"
	"asx/internal/provider/linefile"
)

type checkpoint struct {
	Version int
	linefile.Position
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

type toolResult struct {
	ID            string
	Turn, ItemSeq int
}

type pendingImages struct {
	Offset int64
	Images []model.Attachment
}

func (c checkpoint) encode() (model.Cursor, error) { return linefile.Encode(c) }
func decode(cur model.Cursor) (checkpoint, bool) {
	c := checkpoint{Version: 3}
	if len(cur) == 0 {
		return c, true
	}
	if !linefile.Decode(cur, &c) || c.Version != 3 || !c.Valid() {
		return c, false
	}
	for _, turn := range c.TurnStates {
		if turn == nil || turn.NextItem < 0 || turn.Turn.Seq < 0 {
			return c, false
		}
	}
	return c, true
}
