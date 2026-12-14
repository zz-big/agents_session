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

func TestTurnsOpenedByIDStayAddressable(t *testing.T) {
	r := NewRecorder(key)
	a, created := r.Ensure("a", at(1))
	r.Next(at(2), "")
	again, createdAgain := r.Ensure("a", nil)
	if !created || createdAgain || again != a || r.Current != a {
		t.Fatalf("ensure %d %v %d %v current %d", a, created, again, createdAgain, r.Current)
	}
	if seq, ok := r.Find("a"); !ok || seq != a {
		t.Fatal("native ID lost")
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

func TestToolResultRecordsItsCallOnce(t *testing.T) {
	r := NewRecorder(key)
	seq := r.Next(nil, "")
	call := r.ToolCall(seq, "c", "run", `{"a":1}`, nil)
	first := r.ToolResult(seq, "c", "out", false, nil, nil)
	second := r.ToolResult(seq, "c", "again", true, nil, nil)
	b := r.Flush()
	if b.Items[first].Result == nil || b.Items[first].Result.CallSeq != call || *b.Items[first].Result.OK || b.Items[second].Result != nil || r.Awaits(seq, "c") {
		t.Fatalf("items %+v", b.Items)
	}
}

func TestSessionRowComesWithContentOnly(t *testing.T) {
	r := NewRecorder(key)
	r.SetParent("p")
	r.SetVersion("1")
	if b := r.Flush(); len(b.Sessions) != 0 {
		t.Fatalf("metadata alone wrote %+v", b.Sessions)
	}
	r.Open(at(5))
	b := r.Flush()
	if len(b.Sessions) != 1 || *b.Sessions[0].ParentID != "p" || *b.Sessions[0].AgentVersion != "1" || !b.Sessions[0].LastActiveAt.Equal(*at(5)) {
		t.Fatalf("sessions %+v", b.Sessions)
	}
	if !r.SetCwd("/w") || !r.SetCwd("/w") || r.SetCwd("/other") {
		t.Fatal("the first working directory wins")
	}
	if b := r.Flush(); len(b.Sessions) != 1 || *b.Sessions[0].Cwd != "/w" {
		t.Fatalf("metadata change after content %+v", b.Sessions)
	}
	if b := r.Flush(); len(b.Sessions) != 0 {
		t.Fatal("an empty flush wrote the session")
	}
}

func TestUnknownKindsAreReportedOncePerBatch(t *testing.T) {
	r := NewRecorder(key)
	r.Unknown("x")
	r.Unknown("x")
	if b := r.Flush(); len(b.Diagnostics) != 1 || b.Diagnostics[0].Key != UnknownKey("x") {
		t.Fatalf("diagnostics %+v", b.Diagnostics)
	}
	r.Unknown("x")
	if b := r.Flush(); len(b.Diagnostics) != 1 {
		t.Fatal("the next batch reports it again")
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

func TestRecordingIntoAForgottenTurnPanics(t *testing.T) {
	r := NewRecorder(key)
	first := r.Next(nil, "")
	r.Next(nil, "")
	defer func() {
		if recover() == nil {
			t.Fatal("no panic")
		}
	}()
	r.Add(first, model.ItemAssistantMessage, "late", 0, nil)
}
