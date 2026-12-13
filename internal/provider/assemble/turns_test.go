package assemble

import (
	"testing"

	"asx/internal/model"
)

func TestTurnsNumberTurnsInOrderAndTrackTheCurrentOne(t *testing.T) {
	ts := NewTurns()
	if ts.Active() != nil || !ts.Consistent() {
		t.Fatal("new table must have no current turn and be consistent")
	}
	first := ts.Begin(model.Turn{Session: key, Seq: 9})
	second := ts.Begin(model.Turn{Session: key})
	if first != 0 || second != 1 || ts.Active().Turn.Seq != 1 || ts.At(0).Turn.Seq != 0 || ts.At(2) != nil {
		t.Fatalf("turns %+v", ts)
	}
}

func TestTurnsEnsureFindsATurnByNativeIDOrBeginsOne(t *testing.T) {
	ts := NewTurns()
	seq, created := ts.Ensure("a", model.Turn{Session: key})
	again, createdAgain := ts.Ensure("a", model.Turn{Session: key})
	if seq != 0 || !created || again != 0 || createdAgain || *ts.List[0].Turn.NativeID != "a" {
		t.Fatalf("ensure %d %v %d %v", seq, created, again, createdAgain)
	}
	if turn, ok := ts.Find("a"); !ok || turn.Turn.Seq != 0 {
		t.Fatal("find indexed turn")
	}
	if _, ok := ts.Find("b"); ok {
		t.Fatal("find unknown id")
	}
}

func TestTurnsRejectAnInconsistentTable(t *testing.T) {
	broken := map[string]func(*Turns){
		"current out of range": func(ts *Turns) { ts.Current = 5 },
		"seq out of order":     func(ts *Turns) { ts.List[0].Turn.Seq = 3 },
		"negative next item":   func(ts *Turns) { ts.List[0].NextItem = -1 },
		"missing pending":      func(ts *Turns) { ts.List[0].Pending = nil },
		"index to wrong turn":  func(ts *Turns) { ts.IDs["b"] = 0 },
	}
	for name, breakIt := range broken {
		ts := NewTurns()
		ts.Ensure("a", model.Turn{Session: key})
		breakIt(&ts)
		if ts.Consistent() {
			t.Errorf("%s: accepted", name)
		}
	}
}
