package codex_test

import (
	"os"
	"testing"

	"asx/internal/model"
	"asx/internal/provider/providertest"
)

func lateCase(t testing.TB) providertest.FileCase {
	t.Helper()
	data, err := os.ReadFile("testdata/late.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return providertest.FileCase{Name: "late", Files: map[string]string{".codex/sessions/2026/01/04/rollout-late.jsonl": string(data)}}
}

func TestLateTurnEvents(t *testing.T) {
	c := lateCase(t)
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	d := providertest.Parse(t, factory, c).Sessions[0]
	if len(d.Turns) != 2 || d.Turns[0].End != model.TurnCompleted || d.Turns[1].End != model.TurnCompleted {
		t.Fatalf("turn ends: %+v", d.Turns)
	}
	if d.Turns[0].Model == nil || *d.Turns[0].Model != "model-a-final" || d.Turns[1].Model == nil || *d.Turns[1].Model != "model-b" {
		t.Fatalf("models routed to wrong turns: %+v", d.Turns)
	}
	if len(d.Items) != 8 || len(d.ToolCalls) != 2 {
		t.Fatalf("duplicate late events: %d items, %d calls", len(d.Items), len(d.ToolCalls))
	}
	wantResults := map[string]int{"call-x": 4, "call-y": 3}
	for _, call := range d.ToolCalls {
		if call.NativeID == nil {
			t.Fatal("missing call id")
		}
		want, ok := wantResults[*call.NativeID]
		if !ok || call.TurnSeq != 0 || call.ResultItemSeq == nil || *call.ResultItemSeq != want || call.OK == nil || *call.OK != (*call.NativeID == "call-x") {
			t.Fatalf("late result not linked: %+v", call)
		}
	}
	reasoning := d.Items[5]
	if reasoning.TurnSeq != 0 || reasoning.Kind != model.ItemReasoning || reasoning.Bytes != int64(len("Late thought")+len("FAKE")) {
		t.Fatalf("late reasoning lost metadata: %+v", reasoning)
	}
	if len(d.Usage) != 2 {
		t.Fatalf("usage rows %+v", d.Usage)
	}
	for _, u := range d.Usage {
		want := 0
		if u.Key == "response-b" {
			want = 1
		}
		if u.TurnSeq != want {
			t.Fatalf("usage %s filed under turn %d", u.Key, u.TurnSeq)
		}
	}
	providertest.Golden(t, "testdata/late.golden.json", d)
}
