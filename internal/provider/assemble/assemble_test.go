package assemble

import (
	"strings"
	"testing"
	"time"

	"asx/internal/model"
)

var key = model.SessionKey{Agent: "fake", NativeID: "s"}

func TestItemBoundsOnlyToolTextAndCountsHiddenBytes(t *testing.T) {
	turn := model.Turn{Session: key, Seq: 2}
	long := strings.Repeat("x", ToolTextLimit+10)
	call := newItem(turn, 0, model.ItemToolResult, long, 0, nil)
	if len(*call.Text) != ToolTextLimit || call.Bytes != int64(len(long)) || call.TurnSeq != 2 {
		t.Fatalf("tool item %d bytes %d", len(*call.Text), call.Bytes)
	}
	msg := newItem(turn, 1, model.ItemAssistantMessage, long, 0, nil)
	if len(*msg.Text) != len(long) {
		t.Fatal("message text was truncated")
	}
	hidden := newItem(turn, 2, model.ItemReasoning, "", 40, nil)
	if hidden.Text != nil || hidden.Bytes != 40 {
		t.Fatalf("hidden reasoning %+v", hidden)
	}
	if empty := newItem(turn, 3, model.ItemUserMessage, "", 0, nil); empty.Text == nil || *empty.Text != "" {
		t.Fatal("empty user message must keep empty text")
	}
}

func TestCallsPairWithTheirResultOnce(t *testing.T) {
	r := NewRecorder(key)
	turn := r.Begin(nil, "")
	seq := r.ToolCall(turn, "c1", "run", strings.Repeat("a", 600), nil)
	d := time.Second
	res := r.ToolResult(turn, "c1", "out", false, &d, nil)
	again := r.ToolResult(turn, "c1", "again", true, nil, nil)
	other := r.ToolResult(turn, "other", "other", true, nil, nil)
	b := r.Flush()
	call := b.Items[seq].Call
	if len(*call.Args) != ArgSummaryLimit || *call.NativeID != "c1" || b.Items[seq].Kind != model.ItemToolCall || *b.Items[seq].Text != "run "+strings.Repeat("a", 600) {
		t.Fatalf("call %+v", b.Items[seq])
	}
	if p := b.Items[res].Result; p == nil || p.CallSeq != seq || *p.OK || *p.Duration != d || r.Awaits(turn, "c1") {
		t.Fatalf("result did not pair: %+v", b.Items[res])
	}
	if b.Items[again].Result != nil || b.Items[other].Result != nil {
		t.Fatal("unpaired result reported as paired")
	}
	if err := b.Check(); err != nil || len(b.Items) != 4 {
		t.Fatalf("batch %+v: %v", b, err)
	}
}

func at(min int) *time.Time {
	t := time.Date(2026, 1, 1, 9, min, 0, 0, time.UTC)
	return &t
}
