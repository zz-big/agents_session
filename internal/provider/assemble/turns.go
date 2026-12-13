package assemble

import "asx/internal/model"

type Turns struct {
	List    []Turn
	Current int
	IDs     map[string]int `json:",omitempty"`
}

func NewTurns() Turns { return Turns{Current: -1} }

func (ts *Turns) Begin(turn model.Turn) int {
	turn.Seq = len(ts.List)
	ts.List = append(ts.List, NewTurn(turn))
	ts.Current = turn.Seq
	return turn.Seq
}

func (ts *Turns) Ensure(id string, turn model.Turn) (seq int, created bool) {
	if seq, ok := ts.IDs[id]; ok {
		return seq, false
	}
	turn.NativeID = new(id)
	seq = ts.Begin(turn)
	if ts.IDs == nil {
		ts.IDs = map[string]int{}
	}
	ts.IDs[id] = seq
	return seq, true
}

func (ts *Turns) Find(id string) (*Turn, bool) {
	seq, ok := ts.IDs[id]
	if !ok {
		return nil, false
	}
	return &ts.List[seq], true
}

func (ts *Turns) At(seq int) *Turn {
	if !ts.Has(seq) {
		return nil
	}
	return &ts.List[seq]
}

func (ts *Turns) Active() *Turn { return ts.At(ts.Current) }

func (ts *Turns) Has(seq int) bool { return seq >= 0 && seq < len(ts.List) }

func (ts *Turns) Consistent() bool {
	if ts.Current < -1 || ts.Current >= len(ts.List) {
		return false
	}
	for i, t := range ts.List {
		if t.Turn.Seq != i || t.NextItem < 0 || t.Pending == nil {
			return false
		}
	}
	for id, seq := range ts.IDs {
		if !ts.Has(seq) || ts.List[seq].Turn.NativeID == nil || *ts.List[seq].Turn.NativeID != id {
			return false
		}
	}
	return true
}
