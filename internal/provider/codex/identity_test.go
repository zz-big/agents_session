package codex_test

import (
	"os"
	"testing"

	"asx/internal/model"
	"asx/internal/provider/providertest"
)

const (
	parentID  = "11111111-1111-4111-8111-111111111111"
	childID   = "22222222-2222-4222-8222-222222222222"
	resumedID = "33333333-3333-4333-8333-333333333333"
)

// A forked subagent rollout starts with its own header, then a copy of the
// parent's; a resumed rollout carries the original session id but has its own
// file. Every rollout file must stay its own session, so no file overwrites
// another's items and every tool call still names its own call item.
func identityCase(t testing.TB) providertest.FileCase {
	t.Helper()
	files := map[string]string{}
	for name, id := range map[string]string{"fork-parent": parentID, "fork-child": childID, "resumed": resumedID} {
		b, err := os.ReadFile("testdata/" + name + ".jsonl")
		if err != nil {
			t.Fatal(err)
		}
		files[".codex/sessions/2026/01/03/rollout-2026-01-03T00-00-00-"+id+".jsonl"] = string(b)
	}
	return providertest.FileCase{Name: "identity", Files: files}
}

func TestEachRolloutFileIsItsOwnSession(t *testing.T) {
	c := identityCase(t)
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	snap := providertest.Parse(t, factory, c)
	byID := map[string]int{}
	for i, d := range snap.Sessions {
		byID[d.Session.Key.NativeID] = i
	}
	if len(snap.Sessions) != 3 {
		t.Fatalf("sessions %v", byID)
	}
	for id, want := range map[string]int{parentID: 4, childID: 2, resumedID: 2} {
		i, ok := byID[id]
		if !ok {
			t.Fatalf("session %s missing: %v", id, byID)
		}
		d := snap.Sessions[i]
		if len(d.Items) != want || len(d.Turns) != 1 {
			t.Errorf("%s: %d items, %d turns", id, len(d.Items), len(d.Turns))
		}
		kinds := map[[2]int]model.ItemKind{}
		for _, item := range d.Items {
			kinds[[2]int{item.TurnSeq, item.Seq}] = item.Kind
		}
		for _, call := range d.ToolCalls {
			if kinds[[2]int{call.TurnSeq, call.ItemSeq}] != model.ItemToolCall {
				t.Errorf("%s: tool call %v names a %s item", id, *call.NativeID, kinds[[2]int{call.TurnSeq, call.ItemSeq}])
			}
		}
	}
	child := snap.Sessions[byID[childID]].Session
	if child.ParentID == nil || *child.ParentID != parentID {
		t.Fatalf("fork parent %v", child.ParentID)
	}
	if p := snap.Sessions[byID[resumedID]].Session.ParentID; p != nil {
		t.Fatalf("a resumed rollout is not a subagent: %v", *p)
	}
}
