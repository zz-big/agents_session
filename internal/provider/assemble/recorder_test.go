package assemble

import (
	"encoding/json"
	"testing"

	"asx/internal/model"
)

func TestNextClosesTheOpenTurnAsUnknownAndForgetsIt(t *testing.T) {
	r := NewRecorder(key)
	first := r.Next(at(1), "")
	r.Add(first, model.ItemUserMessage, "a", 0, at(1))
	second := r.Next(at(2), "")
	b := r.Flush()
	if first != 0 || second != 1 || r.Has(first) || !r.Has(second) {
		t.Fatalf("turns %d %d live %v", first, second, r.Turns)
	}
	if len(b.Turns) != 2 || b.Turns[0].End != model.TurnUnknown || b.Turns[1].End != model.TurnOpen {
		t.Fatalf("turn rows %+v", b.Turns)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
}

func TestTurnEndsOnlyMoveForward(t *testing.T) {
	r := NewRecorder(key)
	seq := r.Begin(at(1), "")
	r.Finish(seq, model.TurnUnknown, nil)
	r.Finish(seq, model.TurnCompleted, at(3))
	r.Finish(seq, model.TurnInterrupted, at(4))
	r.Finish(seq, model.TurnOpen, nil)
	if got := r.Turns[seq].Turn; got.End != model.TurnCompleted || !got.EndedAt.Equal(*at(3)) {
		t.Fatalf("turn %+v", got)
	}
}

func TestRecorderStateSurvivesTheCursorAndFailsWhenCorrupt(t *testing.T) {
	r := NewRecorder(key)
	seq, _ := r.Ensure("a", at(1))
	r.ToolCall(seq, "c", "run", "", nil)
	r.Flush()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var back Recorder
	if err := json.Unmarshal(data, &back); err != nil || !back.Consistent() || !back.Awaits(seq, "c") {
		t.Fatalf("restored %+v %v", back, err)
	}
	back.IDs["a"] = 7
	if back.Consistent() {
		t.Fatal("a native ID pointing nowhere is consistent")
	}
}
