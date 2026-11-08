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
	OwnHeader     bool // the header for the file's own id has been read

	fileID string // thread id from the rollout file name; set on every Parse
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
