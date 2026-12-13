package linefile

import (
	"testing"
	"time"
)

type pendingV1 struct{ Name string }
type pendingV2 struct{ Label string }
type stateV1 struct {
	Checkpoint
	Pending map[string]pendingV1
	At      *time.Time
}
type stateV2 struct {
	Checkpoint
	Pending map[string]pendingV2
	At      *time.Time
}
type stateRetagged struct {
	Checkpoint
	Pending map[string]pendingV1 `json:"p"`
	At      *time.Time
}
type stateSame struct {
	Checkpoint
	Pending map[string]pendingV1
	At      *time.Time
	hidden  int
}
type node struct {
	Next *node
	Kids []node
}

func encoded(t *testing.T, v any) []byte {
	t.Helper()
	cur, err := Encode(v)
	if err != nil {
		t.Fatal(err)
	}
	return cur
}

func TestCursorFromAnotherStateShapeDoesNotDecode(t *testing.T) {
	cur := encoded(t, &stateV1{Checkpoint: Checkpoint{Position: Position{Offset: 4}}, Pending: map[string]pendingV1{"c": {Name: "run"}}})
	if !Decode(cur, &stateV1{}) || !Decode(cur, &stateSame{}) {
		t.Fatal("cursor of the same shape did not decode")
	}
	if Decode(cur, &stateV2{}) {
		t.Fatal("renamed nested field decoded")
	}
	if Decode(cur, &stateRetagged{}) {
		t.Fatal("changed json tag decoded")
	}
}

func TestShapeHandlesRecursiveTypes(t *testing.T) {
	if shape(&node{}) == "" || shape(&node{}) != shape(&node{Next: &node{}}) {
		t.Fatal("recursive shape unstable")
	}
}
