package claudecode_test

import (
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider/providertest"
)

func queuedCase(t testing.TB) providertest.FileCase {
	t.Helper()
	return providertest.FileCase{Name: "queued", Files: map[string]string{".claude/projects/example/session-queued.jsonl": providertest.Fixture(t, "queued")}}
}
func TestQueuedInputsAndOwnership(t *testing.T) {
	c := queuedCase(t)
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	snap := providertest.Parse(t, factory, c)
	if len(snap.Diagnostics) != 0 || len(snap.Sessions) != 1 {
		t.Fatalf("snapshot %+v", snap)
	}
	d := snap.Sessions[0]
	if len(d.Turns) != 7 || len(d.Items) != 16 || len(d.Usage) != 7 {
		t.Fatalf("counts turns=%d items=%d usage=%d", len(d.Turns), len(d.Items), len(d.Usage))
	}
	prompts := make([]string, 7)
	for _, item := range d.Items {
		if item.Kind == model.ItemUserMessage {
			if prompts[item.TurnSeq] != "" {
				t.Fatal("duplicate input in a turn")
			}
			prompts[item.TurnSeq] = *item.Text
		}
	}
	if strings.Join(prompts, "|") != "First prompt|First queued prompt|Same queued text|Same queued text|User before queued mirror|Legacy queued prompt|Final real prompt" {
		t.Fatalf("prompts %+v", prompts)
	}
	for i, turn := range d.Turns {
		end := model.TurnCompleted
		if i == 6 {
			end = model.TurnOpen
		}
		if turn.End != end {
			t.Fatalf("turn %d end %s", i, turn.End)
		}
	}
	if d.Turns[1].NativeID == nil || *d.Turns[1].NativeID != "p1" {
		t.Fatal("user mirror lost prompt id")
	}
	if d.Turns[5].StartedAt == nil || d.Turns[5].StartedAt.Day() != 1 {
		t.Fatal("queued timestamp fallback lost")
	}
	var total int64
	for _, usage := range d.Usage {
		want := map[string]int{"m0": 0, "m1": 1, "m2": 2, "m3": 3, "m4": 4, "m5": 5, "m6": 6}[usage.Key]
		if usage.TurnSeq != want {
			t.Fatalf("usage %s belongs to %d, want %d", usage.Key, usage.TurnSeq, want)
		}
		total += *usage.OutputTokens
	}
	if total != 40 {
		t.Fatalf("total %d", total)
	}
	call := d.ToolCalls[0]
	if call.TurnSeq != 0 || call.ResultItemSeq == nil || *call.ResultItemSeq != 3 || call.OK == nil || !*call.OK {
		t.Fatalf("initial result moved to queue turn: %+v", call)
	}
	providertest.Golden(t, "testdata/queued.golden.json", snap)
}
func TestQueuedSidechainPolicy(t *testing.T) {
	content := strings.ReplaceAll(providertest.Fixture(t, "queued"), `"isSidechain":false`, `"isSidechain":true`)
	c := providertest.FileCase{Name: "queued-child", Files: map[string]string{childPath: content}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	d := providertest.Parse(t, factory, c).Sessions[0]
	if d.Session.ParentID == nil || len(d.Turns) != 7 {
		t.Fatal("child queue lost")
	}
	main := providertest.Parse(t, factory, providertest.FileCase{Name: "main-sidechain", Files: map[string]string{mainPath: content}})
	if len(main.Sessions) != 0 {
		t.Fatal("main sidechain should be ignored")
	}
}

func TestQueuedMirrorsKeepLatestInput(t *testing.T) {
	content := providertest.Fixture(t, "queued") + `{"type":"user","uuid":"different-event","deliveryId":"d1","message":{"content":"First queued prompt"}}
{"type":"user","uuid":"u1","promptId":"p1","message":{"content":"First queued prompt"}}
{"type":"assistant","uuid":"fresh-a","message":{"id":"fresh-response","content":[{"type":"text","text":"Latest answer"}],"stop_reason":"end_turn","usage":{"output_tokens":1}}}
`
	c := providertest.FileCase{Name: "late-mirrors", Files: map[string]string{".claude/projects/example/session-queued.jsonl": content}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	d := providertest.Parse(t, factory, c).Sessions[0]
	if len(d.Turns) != 7 || len(d.Items) != 17 || d.Items[len(d.Items)-1].TurnSeq != 6 || d.Turns[6].End != model.TurnCompleted {
		t.Fatalf("mirror changed current input: %+v", d)
	}
}

func TestConflictingInputIdentitiesAreDiagnosed(t *testing.T) {
	content := `{"type":"user","uuid":"u-a","deliveryId":"d-a","message":{"content":"First"}}
{"type":"user","uuid":"u-b","deliveryId":"d-b","message":{"content":"Second"}}
{"type":"attachment","uuid":"bad-queue","attachment":{"type":"queued_command","source_uuid":"u-a","delivery_id":"d-b","origin":{"kind":"human"},"prompt":"Conflicting identities"}}
{"type":"assistant","uuid":"after-conflict","message":{"id":"after-conflict","content":[{"type":"text","text":"Second answer"}]}}
`
	c := providertest.FileCase{Name: "conflicting-input", Files: map[string]string{mainPath: content}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	snap := providertest.Parse(t, factory, c)
	if len(snap.Diagnostics) != 1 || snap.Diagnostics[0].Message != "conflicting Claude input identities" || snap.Diagnostics[0].Source.Agent != "claudecode" {
		t.Fatalf("diagnostics %+v", snap.Diagnostics)
	}
	d := snap.Sessions[0]
	if len(d.Turns) != 2 || len(d.Items) != 3 || d.Items[2].TurnSeq != 1 {
		t.Fatal("conflict merged inputs or changed current turn")
	}
}

func FuzzQueuedCursor(f *testing.F) { providertest.FuzzCursor(f, factory, queuedCase(f)) }

func TestQueuedDuplicateResultKeepsContext(t *testing.T) {
	content := providertest.Fixture(t, "queued") + `{"type":"user","uuid":"result-copy","parentUuid":"u6","message":{"content":[{"type":"tool_result","tool_use_id":"call-initial","content":"Initial result"}]}}
{"type":"assistant","uuid":"after-result-copy","parentUuid":"result-copy","message":{"id":"after-result-copy","content":[{"type":"text","text":"Latest answer"}],"stop_reason":"end_turn"}}
`
	c := providertest.FileCase{Name: "result-copy", Files: map[string]string{".claude/projects/example/session-queued.jsonl": content}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	d := providertest.Parse(t, factory, c).Sessions[0]
	if len(d.Items) != 17 || d.Items[16].TurnSeq != 6 || d.ToolCalls[0].ResultItemSeq == nil || *d.ToolCalls[0].ResultItemSeq != 3 {
		t.Fatal("duplicate result changed ownership or duplicated content")
	}
}
