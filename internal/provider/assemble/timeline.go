package assemble

import (
	"time"

	"asx/internal/model"
)

type Timeline struct {
	Session model.Session
	Turns   int
	Ended   bool
	Current *Turn
}

func NewTimeline(session model.Session) Timeline { return Timeline{Session: session} }

func (l *Timeline) Consistent() bool {
	if l.Turns < 0 {
		return false
	}
	if l.Current == nil {
		return l.Turns == 0
	}
	return l.Current.Turn.Seq == l.Turns-1 && l.Current.NextItem >= 0 && l.Current.Pending != nil
}

func (l *Timeline) Begin(at *time.Time, b *model.Batch) *Turn {
	t := NewTurn(model.Turn{Session: l.Session.Key, Seq: l.Turns, StartedAt: at, End: model.TurnOpen})
	l.Current, l.Ended = &t, false
	l.Turns++
	if at != nil && (l.Session.StartedAt == nil || at.Before(*l.Session.StartedAt)) {
		l.Session.StartedAt = at
	}
	l.Touch(at, b)
	return l.Current
}

func (l *Timeline) Next(at *time.Time, nativeID *string, b *model.Batch) *Turn {
	l.Close(model.TurnUnknown, b)
	t := l.Begin(at, b)
	t.Turn.NativeID = nativeID
	b.Turns = append(b.Turns, t.Turn)
	return t
}

func (l *Timeline) Open(at *time.Time, b *model.Batch) *Turn {
	if l.Current == nil || l.Ended {
		l.Begin(nil, b)
		b.Turns = append(b.Turns, l.Current.Turn)
	}
	l.Touch(at, b)
	return l.Current
}

func (l *Timeline) Active() bool { return l.Current != nil && !l.Ended }

func (l *Timeline) Touch(at *time.Time, b *model.Batch) {
	if at != nil && (l.Session.LastActiveAt == nil || at.After(*l.Session.LastActiveAt)) {
		l.Session.LastActiveAt = at
	}
	b.Sessions = []model.Session{l.Session}
}

func (l *Timeline) End(end model.TurnEnd, at *time.Time, b *model.Batch) {
	if !l.Active() {
		return
	}
	l.Current.Turn.End = end
	l.Current.Turn.EndedAt = at
	l.Ended = true
	l.Touch(at, b)
	b.Turns = append(b.Turns, l.Current.Turn)
}

func (l *Timeline) Close(end model.TurnEnd, b *model.Batch) {
	if !l.Active() {
		return
	}
	l.Current.Turn.End = end
	l.Ended = true
	b.Turns = append(b.Turns, l.Current.Turn)
}

func Millis(ms int64) *time.Time {
	if ms <= 0 {
		return nil
	}
	t := time.UnixMilli(ms).UTC()
	return &t
}
