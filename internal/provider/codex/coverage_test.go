package codex_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"asx/internal/model"

	"asx/internal/provider/providertest"
)

func fileCase(t testing.TB, name, rel string) providertest.FileCase {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return providertest.FileCase{Name: name, Files: map[string]string{rel: string(b)}}
}

func coverageCases(t testing.TB) []providertest.FileCase {
	titled := cases(t)[0]
	for path, content := range indexCase(t).Files {
		titled.Files[path] = content
	}
	titled.Name = "titled"
	return append(cases(t), titled, identityCase(t), externalImageCase(t),
		fileCase(t, "late", ".codex/sessions/2026/01/04/rollout-late.jsonl"),
		fileCase(t, "diverge", ".codex/sessions/2026/01/02/rollout-diverge.jsonl"),
		fileCase(t, "gap", ".codex/sessions/2026/01/03/rollout-gap.jsonl"),
		fileCase(t, "outcomes", ".codex/sessions/2026/01/05/rollout-outcomes.jsonl"),
		fileCase(t, "tools", ".codex/sessions/2026/01/06/rollout-tools.jsonl"))
}

func TestSuite(t *testing.T) {
	providertest.Suite{
		New:      factory,
		Contract: append(cases(t), indexCase(t), externalImageCase(t)),
		Coverage: coverageCases(t),
	}.Run(t)
}

func TestToolsFixtureCapturesEveryToolKindAndItsOutputImages(t *testing.T) {
	c := fileCase(t, "tools", ".codex/sessions/2026/01/06/rollout-tools.jsonl")
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	snap := providertest.Parse(t, factory, c)
	d := snap.Sessions[0]
	var names []string
	var failed int
	for _, call := range d.ToolCalls {
		names = append(names, call.Name)
		if call.ResultItemSeq == nil || call.OK == nil {
			t.Fatalf("unfinished call %+v", call)
		}
		if !*call.OK {
			failed++
		}
	}
	if strings.Join(names, ",") != "FileChange,WebSearch,wait,docs/lookup,docs/lookup,docs/lookup" || failed != 2 {
		t.Fatalf("calls %v, failed %d", names, failed)
	}
	if len(d.Attachments) != 2 || len(snap.Diagnostics) != 0 {
		t.Fatalf("attachments %+v diagnostics %+v", d.Attachments, snap.Diagnostics)
	}
}

func TestToolItemsReadTheFieldsCodexWritesForEachKind(t *testing.T) {
	c := fileCase(t, "tools", ".codex/sessions/2026/01/06/rollout-tools.jsonl")
	d := providertest.Parse(t, factory, c).Sessions[0]
	texts := map[int]string{}
	for _, it := range d.Items {
		if it.Text != nil {
			texts[it.Seq] = *it.Text
		}
	}
	want := map[string]struct{ args, result string }{
		"search-1": {`{"type":"search","query":"example query","queries":["example query"]}`, "Example page https://example.com/a\nfake snippet"},
		"agent-1":  {`{"receiver_thread_ids":["thread-child"]}`, ""},
		"mcp-1":    {`{"q":"fake"}`, "fake doc text"},
		"mcp-2":    {`{"q":"bad"}`, "fake tool error"},
		"mcp-3":    {`{}`, "fake transport error"},
	}
	for _, call := range d.ToolCalls {
		w, ok := want[*call.NativeID]
		if !ok {
			continue
		}
		if call.ArgSummary == nil || *call.ArgSummary != w.args || call.ResultItemSeq == nil || texts[*call.ResultItemSeq] != w.result {
			t.Errorf("%s: args %v result %q, want %s and %q", *call.NativeID, deref(call.ArgSummary), texts[deref(call.ResultItemSeq)], w.args, w.result)
		}
	}
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func TestUnknownRecordKindsAreReportedOncePerKind(t *testing.T) {
	c := fileCase(t, "tools", ".codex/sessions/2026/01/06/rollout-tools.jsonl")
	extra := `{"timestamp":"2026-01-06T00:00:10Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"turn-tools","item":{"type":"FutureItem","id":"f1"}}}` + "\n" +
		`{"timestamp":"2026-01-06T00:00:11Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"turn-tools","item":{"type":"FutureItem","id":"f2"}}}` + "\n" +
		`{"timestamp":"2026-01-06T00:00:12Z","type":"future_record","payload":{}}` + "\n"
	for rel := range c.Files {
		c.Files[rel] += extra
	}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	var keys []string
	for _, d := range providertest.Parse(t, factory, c).Diagnostics {
		if d.Code != model.DiagnosticUnknownRecord {
			t.Fatalf("diagnostic %+v", d)
		}
		keys = append(keys, d.Key)
	}
	if strings.Join(keys, ",") != "kind:event_msg/item_completed/FutureItem,kind:future_record" {
		t.Fatalf("keys %v", keys)
	}
}

func TestOutcomesFixtureEndsInErrorAndTimesTheCommand(t *testing.T) {
	c := fileCase(t, "outcomes", ".codex/sessions/2026/01/05/rollout-outcomes.jsonl")
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	d := providertest.Parse(t, factory, c).Sessions[0]
	if len(d.Turns) != 1 || d.Turns[0].End != model.TurnError {
		t.Fatalf("turns %+v", d.Turns)
	}
	if len(d.ToolCalls) != 1 || d.ToolCalls[0].Duration == nil || *d.ToolCalls[0].Duration != 1500*time.Millisecond {
		t.Fatalf("tool calls %+v", d.ToolCalls)
	}
}
