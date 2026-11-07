package capture

import (
	"testing"
	"time"

	"asx/internal/model"
)

func TestDebounceSourcesHaveIndependentDeadlines(t *testing.T) {
	d := newSourceDebouncer(10 * time.Millisecond)
	now := time.Unix(100, 0)
	a := model.SourceRef{Path: "/a"}
	b := model.SourceRef{Path: "/b"}
	d.add(now, nil, a)
	d.add(now.Add(8*time.Millisecond), nil, b)
	due, ok := d.next()
	if !ok || !due.Equal(now.Add(10*time.Millisecond)) {
		t.Fatal("second source postponed first")
	}
	ready := d.ready(due)
	if len(ready) != 1 || ready[0].ref != a {
		t.Fatalf("ready %+v", ready)
	}
	due, ok = d.next()
	if !ok || !due.Equal(now.Add(18*time.Millisecond)) {
		t.Fatal("second source lost its own deadline")
	}
}
func TestContinuousEventsHaveBoundedWait(t *testing.T) {
	d := newSourceDebouncer(10 * time.Millisecond)
	now := time.Unix(100, 0)
	ref := model.SourceRef{Path: "/a"}
	for elapsed := time.Duration(0); elapsed <= 39*time.Millisecond; elapsed += time.Millisecond {
		d.add(now.Add(elapsed), nil, ref)
	}
	due, ok := d.next()
	if !ok || !due.Equal(now.Add(40*time.Millisecond)) {
		t.Fatalf("deadline %v", due)
	}
	if len(d.ready(due)) != 1 {
		t.Fatal("continuous events never became ready")
	}
	if _, ok = d.next(); ok {
		t.Fatal("drained deadline retained")
	}
	d.add(due, nil, ref)
	next, _ := d.next()
	if !next.Equal(due.Add(10 * time.Millisecond)) {
		t.Fatal("new burst reused old maximum wait")
	}
}
