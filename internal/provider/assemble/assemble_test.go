package assemble

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"asx/internal/model"
)

var key = model.SessionKey{Agent: "fake", NativeID: "s"}

func TestItemBoundsOnlyToolTextAndCountsHiddenBytes(t *testing.T) {
	turn := model.Turn{Session: key, Seq: 2}
	long := strings.Repeat("x", ToolTextLimit+10)
	call := Item(turn, 0, model.ItemToolResult, long, 0, nil)
	if len(*call.Text) != ToolTextLimit || call.Bytes != int64(len(long)) || call.TurnSeq != 2 {
		t.Fatalf("tool item %d bytes %d", len(*call.Text), call.Bytes)
	}
	msg := Item(turn, 1, model.ItemAssistantMessage, long, 0, nil)
	if len(*msg.Text) != len(long) {
		t.Fatal("message text was truncated")
	}
	hidden := Item(turn, 2, model.ItemReasoning, "", 40, nil)
	if hidden.Text != nil || hidden.Bytes != 40 {
		t.Fatalf("hidden reasoning %+v", hidden)
	}
	if empty := Item(turn, 3, model.ItemUserMessage, "", 0, nil); empty.Text == nil || *empty.Text != "" {
		t.Fatal("empty user message must keep empty text")
	}
}

func TestBoundedKeepsValidUTF8(t *testing.T) {
	if got := bounded("abé", 3); got != "ab" {
		t.Fatalf("got %q", got)
	}
}

func TestCallsPairWithTheirResultOnce(t *testing.T) {
	var b model.Batch
	turn := NewTurn(model.Turn{Session: key, Seq: 1})
	seq := turn.Add(model.ItemToolCall, CallText("run", strings.Repeat("a", 600)), 0, nil, &b)
	call := turn.Call("c1", "run", strings.Repeat("a", 600), seq, &b)
	if len(*call.ArgSummary) != ArgSummaryLimit || !turn.Awaits("c1") || *call.NativeID != "c1" {
		t.Fatalf("call %+v", call)
	}
	d := time.Second
	res := turn.Add(model.ItemToolResult, "out", 0, nil, &b)
	if !turn.Result("c1", res, false, &d, &b) || turn.Awaits("c1") {
		t.Fatal("result did not pair")
	}
	if turn.Result("c1", res, true, nil, &b) || turn.Result("other", res, true, nil, &b) {
		t.Fatal("unpaired result reported as paired")
	}
	last := b.ToolCalls[len(b.ToolCalls)-1]
	if *last.ResultItemSeq != res || *last.OK || *last.Duration != d || len(b.Items) != 2 || b.Items[1].Seq != 1 {
		t.Fatalf("batch %+v", b)
	}
}

func TestCallWithoutIDIsNotAwaited(t *testing.T) {
	var b model.Batch
	turn := Turn{Turn: model.Turn{Session: key}}
	call := turn.Call("", "run", "", 0, &b)
	if call.NativeID != nil || call.ArgSummary != nil || len(turn.Pending) != 0 || len(b.ToolCalls) != 1 {
		t.Fatalf("call %+v pending %v", call, turn.Pending)
	}
}

func TestAttachmentDefaultsMediaTypeAndDropsOversizedData(t *testing.T) {
	a := Attachment(model.AttachmentImage, "", []byte("png"))
	if a.MediaType != "application/octet-stream" || string(a.Data) != "png" || a.Bytes != 3 {
		t.Fatalf("attachment %+v", a)
	}
	big := Attachment(model.AttachmentFile, "text/plain", make([]byte, model.MaxAttachmentBytes+1))
	if big.Data != nil || big.Bytes != model.MaxAttachmentBytes+1 {
		t.Fatalf("oversized attachment kept data: %d", len(big.Data))
	}
}

func TestSeenIDsAreRememberedAndOmittedWhenUnused(t *testing.T) {
	var turn Turn
	if turn.HasSeen("i1") {
		t.Fatal("empty turn has seen an id")
	}
	turn.MarkSeen("i1")
	if !turn.HasSeen("i1") {
		t.Fatal("id not remembered")
	}
	data, err := json.Marshal(NewTurn(model.Turn{}))
	if err != nil || strings.Contains(string(data), "Seen") {
		t.Fatalf("unused Seen serialized: %s %v", data, err)
	}
}

func TestTimeIsUTCMillisecondsAndNilWhenUnparsable(t *testing.T) {
	got := Time("2026-01-02T03:04:05.678901+02:00")
	want := time.Date(2026, 1, 2, 1, 4, 5, 678e6, time.UTC)
	if got == nil || !got.Equal(want) || got.Location() != time.UTC {
		t.Fatalf("got %v", got)
	}
	if Time("") != nil || Time("yesterday") != nil {
		t.Fatal("unparsable time returned a value")
	}
}

func TestToolCallAddsTheCallItemAndAwaitsItsResult(t *testing.T) {
	var b model.Batch
	turn := NewTurn(model.Turn{Session: key, Seq: 1})
	turn.Add(model.ItemUserMessage, "go", 0, nil, &b)
	seq := turn.ToolCall("c1", "run", `{"a":1}`, nil, &b)
	if seq != 1 || *b.Items[1].Text != `run {"a":1}` || b.Items[1].Kind != model.ItemToolCall || !turn.Awaits("c1") || b.ToolCalls[0].ItemSeq != 1 {
		t.Fatalf("seq %d batch %+v", seq, b)
	}
}

func TestTurnAttacherNumbersAttachmentsOfTheTurnItem(t *testing.T) {
	var b model.Batch
	turn := NewTurn(model.Turn{Session: key, Seq: 2})
	turn.Attacher(3, &b).Add("a:0", Attachment(model.AttachmentImage, "image/png", []byte("png")), nil)
	if a := b.Attachments[0]; a.Session != key || a.TurnSeq != 2 || a.ItemSeq != 3 || a.Index != 0 {
		t.Fatalf("attachment %+v", a)
	}
}
