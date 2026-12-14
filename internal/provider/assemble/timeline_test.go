package assemble

import (
	"testing"
	"time"

	"asx/internal/model"
)

func at(min int) *time.Time {
	t := time.Date(2026, 1, 1, 9, min, 0, 0, time.UTC)
	return &t
}

func TestTimelineBeginNumbersTurnsAndWidensSessionTimes(t *testing.T) {
	l := NewTimeline(model.Session{Key: key})
	var b model.Batch
	l.Begin(at(5), &b)
	l.Begin(at(2), &b)
	l.Touch(at(9), &b)
	if l.Turns != 2 || l.Current.Turn.Seq != 1 || l.Current.Turn.End != model.TurnOpen {
		t.Fatalf("turns %d current %+v", l.Turns, l.Current.Turn)
	}
	if !l.Session.StartedAt.Equal(*at(2)) || !l.Session.LastActiveAt.Equal(*at(9)) {
		t.Fatalf("session times %v %v", l.Session.StartedAt, l.Session.LastActiveAt)
	}
	if len(b.Sessions) != 1 || !b.Sessions[0].LastActiveAt.Equal(*at(9)) {
		t.Fatalf("batch sessions %+v", b.Sessions)
	}
}

func TestTimelineOpenStartsAnUnknownStartTurnOnlyWhenNoneIsActive(t *testing.T) {
	l := NewTimeline(model.Session{Key: key})
	var b model.Batch
	first := l.Open(at(1), &b)
	if first.Turn.StartedAt != nil || len(b.Turns) != 1 {
		t.Fatalf("open turn %+v, batch turns %d", first.Turn, len(b.Turns))
	}
	if again := l.Open(at(2), &b); again != first || len(b.Turns) != 1 {
		t.Fatal("open must reuse the active turn")
	}
	l.End(model.TurnCompleted, at(3), &b)
	if next := l.Open(at(4), &b); next.Turn.Seq != 1 {
		t.Fatalf("open after end got seq %d", next.Turn.Seq)
	}
}

func TestTimelineFirstEndWinsAndCloseLeavesEndTimeUnknown(t *testing.T) {
	l := NewTimeline(model.Session{Key: key})
	var b model.Batch
	l.Begin(at(1), &b)
	l.End(model.TurnInterrupted, at(2), &b)
	l.End(model.TurnCompleted, at(3), &b)
	l.Close(model.TurnUnknown, &b)
	if l.Current.Turn.End != model.TurnInterrupted || !l.Current.Turn.EndedAt.Equal(*at(2)) || len(b.Turns) != 1 {
		t.Fatalf("turn %+v, batch turns %d", l.Current.Turn, len(b.Turns))
	}
	l.Begin(at(4), &b)
	l.Close(model.TurnUnknown, &b)
	if l.Current.Turn.End != model.TurnUnknown || l.Current.Turn.EndedAt != nil {
		t.Fatalf("closed turn %+v", l.Current.Turn)
	}
}

func TestTimelineIsConsistentOnlyWhenTheTurnCountMatchesTheCurrentTurn(t *testing.T) {
	l := NewTimeline(model.Session{Key: key})
	var b model.Batch
	if !l.Consistent() {
		t.Fatal("empty timeline must be consistent")
	}
	l.Begin(nil, &b)
	if !l.Consistent() {
		t.Fatal("consistent timeline must resume")
	}
	l.Turns = 3
	if l.Consistent() {
		t.Fatal("turn count out of step with the current turn must not resume")
	}
}

func TestMillisIsUTCAndUnknownWhenNotPositive(t *testing.T) {
	if Millis(0) != nil || Millis(-1) != nil {
		t.Fatal("non-positive millis must be unknown")
	}
	if got := Millis(1767258300000); got.Location() != time.UTC || got.UnixMilli() != 1767258300000 {
		t.Fatalf("got %v", got)
	}
}

func TestTimelineNextClosesTheActiveTurnAsUnknownAndRecordsTheNewOne(t *testing.T) {
	l := NewTimeline(model.Session{Key: key})
	var b model.Batch
	l.Next(at(1), nil, &b)
	id := "t2"
	next := l.Next(at(2), &id, &b)
	if next.Turn.Seq != 1 || *next.Turn.NativeID != "t2" || !next.Turn.StartedAt.Equal(*at(2)) || len(b.Turns) != 3 {
		t.Fatalf("next %+v, batch turns %d", next.Turn, len(b.Turns))
	}
	if b.Turns[1].Seq != 0 || b.Turns[1].End != model.TurnUnknown || b.Turns[2].NativeID == nil || b.Turns[2].End != model.TurnOpen {
		t.Fatalf("batch turns %+v", b.Turns)
	}
}
