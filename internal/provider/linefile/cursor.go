package linefile

import (
	"encoding/json"

	"asx/internal/model"
)

type envelope struct {
	State json.RawMessage
	Shape string
	Sum   string
}

func Encode(state any) (model.Cursor, error) {
	data, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope{State: data, Shape: shape(state), Sum: digest(data)})
}

func Decode(cur model.Cursor, state any) bool {
	var e envelope
	if json.Unmarshal(cur, &e) != nil || digest(e.State) != e.Sum || e.Shape != shape(state) {
		return false
	}
	return json.Unmarshal(e.State, state) == nil
}

type Checkpoint struct {
	Position
	Source string
}

func (c *Checkpoint) Base() *Checkpoint { return c }

type State interface {
	Base() *Checkpoint
}
