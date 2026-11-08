package codex

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"asx/internal/model"
)

type checkpoint struct {
	Version       int
	Offset        int64
	Prefix        string
	Session       model.Session
	CurrentTurn   string
	TurnStates    map[string]*turnState
	LastReasoning *model.Item
	PrevTotal     *tokens
	Records       bool
}
type envelope struct {
	State json.RawMessage
	Sum   string
}

func (c checkpoint) encode() (model.Cursor, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	return json.Marshal(envelope{data, hex.EncodeToString(sum[:])})
}
func decode(cur model.Cursor) (checkpoint, bool) {
	c := checkpoint{Version: 2}
	if len(cur) == 0 {
		return c, true
	}
	var e envelope
	if json.Unmarshal(cur, &e) != nil {
		return c, false
	}
	sum := sha256.Sum256(e.State)
	if hex.EncodeToString(sum[:]) != e.Sum || json.Unmarshal(e.State, &c) != nil {
		return c, false
	}
	if c.Version != 2 || c.Offset <= 0 || len(c.Prefix) != 64 {
		return c, false
	}
	for _, turn := range c.TurnStates {
		if turn == nil || turn.NextItem < 0 || turn.Turn.Seq < 0 {
			return c, false
		}
	}
	return c, true
}
