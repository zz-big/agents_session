package claudecode_test

import (
	"strings"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/provider/providertest"
)

func regressionCase(t testing.TB, name string) providertest.FileCase {
	t.Helper()
	return providertest.FileCase{Name: name, Files: map[string]string{".claude/projects/example/session-" + name + ".jsonl": providertest.Fixture(t, name)}}
}

func onlyUnknownKind(diags []model.Diagnostic, kind string) bool {
	return len(diags) == 1 && diags[0].Code == model.DiagnosticUnknownRecord && diags[0].Key == "kind:"+kind
}

func TestUnknownMetadataIsReportedAndPreservesAncestry(t *testing.T) {
	c := regressionCase(t, "ancestry")
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	snap := providertest.Parse(t, factory, c)
	if !onlyUnknownKind(snap.Diagnostics, "future-metadata") || len(snap.Sessions) != 1 {
		t.Fatalf("snapshot %+v", snap)
	}
	d := snap.Sessions[0]
	if len(d.Turns) != 2 || len(d.Items) != 5 || len(d.Usage) != 3 {
		t.Fatalf("counts %+v", d)
	}
	want := map[string]int{"response-a-1": 0, "response-a-2": 0, "response-b": 1}
	for _, u := range d.Usage {
		seq, ok := want[u.Key]
		if !ok || u.TurnSeq != seq {
			t.Fatalf("response %s belongs to %d, want %d", u.Key, u.TurnSeq, seq)
		}
	}
	if d.Turns[0].End != model.TurnCompleted || d.Turns[1].End != model.TurnOpen {
		t.Fatalf("ends %+v", d.Turns)
	}
	if d.Session.Cwd == nil || *d.Session.Cwd != "/Users/me/team/project" || d.Session.LastActiveAt == nil || d.Session.LastActiveAt.Year() != 2026 {
		t.Fatal("opaque metadata altered session data")
	}
	providertest.Golden(t, "testdata/ancestry.golden.json", snap)
}

func TestLateInterruptionResolvesUnknown(t *testing.T) {
	c := regressionCase(t, "late-interruption")
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	snap := providertest.Parse(t, factory, c)
	d := snap.Sessions[0]
	if len(d.Turns) != 2 || len(d.Items) != 4 || len(d.Usage) != 2 {
		t.Fatalf("counts %+v", d)
	}
	wantTime := time.Date(2026, 1, 1, 0, 0, 2, 0, time.UTC)
	if d.Turns[0].End != model.TurnInterrupted || d.Turns[0].EndedAt == nil || !d.Turns[0].EndedAt.Equal(wantTime) {
		t.Fatalf("late interruption %+v", d.Turns[0])
	}
	if d.Turns[1].End != model.TurnOpen || d.Turns[1].EndedAt != nil {
		t.Fatalf("current turn changed %+v", d.Turns[1])
	}
	expected := map[string]int{"response-a": 0, "response-b": 1}
	for _, u := range d.Usage {
		want, ok := expected[u.Key]
		if !ok || u.TurnSeq != want {
			t.Fatalf("response %s moved to turn %d", u.Key, u.TurnSeq)
		}
	}
	providertest.Golden(t, "testdata/late-interruption.golden.json", snap)
}

func TestInjectedImagesCannotOpenTurns(t *testing.T) {
	c := regressionCase(t, "input-images")
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	snap := providertest.Parse(t, factory, c)
	d := snap.Sessions[0]
	if len(d.Turns) != 6 || len(d.Items) != 6 {
		t.Fatalf("counts turns=%d items=%d", len(d.Turns), len(d.Items))
	}
	var prompts []string
	for _, item := range d.Items {
		if item.Kind != model.ItemUserMessage || item.Text == nil {
			t.Fatalf("item %+v", item)
		}
		prompts = append(prompts, *item.Text)
	}
	if strings.Join(prompts, "|") != "A|||Describe this|Actual request|" {
		t.Fatalf("prompts %+v", prompts)
	}
	images := map[int]int{}
	for _, a := range d.Attachments {
		images[a.TurnSeq]++
	}
	for _, item := range d.Items[1:] {
		if images[item.TurnSeq] != 1 {
			t.Fatalf("turn %d has %d images, want the one its input carried", item.TurnSeq, images[item.TurnSeq])
		}
	}
	if images[d.Items[0].TurnSeq] != 0 {
		t.Fatal("text-only input gained an image")
	}
	providertest.Golden(t, "testdata/input-images.golden.json", snap)
}

func TestLateInterruptionPreservesCompletedTurn(t *testing.T) {
	content := `{"type":"user","uuid":"u-a","message":{"content":"A"}}
{"type":"assistant","uuid":"a-a","parentUuid":"u-a","timestamp":"2026-01-01T00:00:01Z","message":{"id":"m-a","content":[{"type":"text","text":"Done"}],"stop_reason":"end_turn"}}
{"type":"user","uuid":"u-b","message":{"content":"B"}}
{"type":"user","uuid":"interrupt-a","parentUuid":"u-a","timestamp":"2026-01-01T00:00:02Z","message":{"content":"[Request interrupted by user]"}}
{"type":"assistant","uuid":"after-control","parentUuid":"interrupt-a","message":{"id":"m-after","content":[{"type":"text","text":"Late output"}]}}
`
	c := providertest.FileCase{Name: "completed-interruption", Files: map[string]string{mainPath: content}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	d := providertest.Parse(t, factory, c).Sessions[0]
	if len(d.Turns) != 2 || len(d.Items) != 4 || len(d.Usage) != 2 {
		t.Fatalf("counts %+v", d)
	}
	if d.Turns[0].End != model.TurnCompleted || d.Turns[0].EndedAt == nil || d.Turns[0].EndedAt.Second() != 1 || d.Turns[1].End != model.TurnOpen {
		t.Fatalf("control changed terminal state or lost ancestry: %+v", d)
	}
	for _, item := range d.Items {
		if item.Text != nil && *item.Text == "Late output" && item.TurnSeq != 0 {
			t.Fatal("control event lost its parent context")
		}
	}
}

func TestSlashCommandEnvelopesBecomeTheCommandTheUserTyped(t *testing.T) {
	line := func(uuid, parent, text string) string {
		return `{"type":"user","uuid":"` + uuid + `","parentUuid":` + parent + `,"timestamp":"2026-01-01T00:00:0` + uuid[1:] + `Z","cwd":"/Users/me/team/project","message":{"role":"user","content":` + text + `}}` + "\n"
	}
	c := providertest.FileCase{Name: "commands", Files: map[string]string{".claude/projects/example/session-commands.jsonl": line("u1", "null", `"<command-message>review</command-message>\n<command-name>/review</command-name>\n<command-args>the parser</command-args>"`) +
		line("u2", `"u1"`, `[{"type":"text","text":"<command-name>/compact</command-name>\n            <command-message>compact</command-message>\n            <command-args></command-args>"}]`) +
		line("u3", `"u2"`, `"<command-message>broken</command-message>"`)}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	d := providertest.Parse(t, factory, c).Sessions[0]
	var got []string
	for _, it := range d.Items {
		if it.Kind == model.ItemUserMessage {
			got = append(got, *it.Text)
		}
	}
	if strings.Join(got, "|") != "/review the parser|/compact" || len(d.Turns) != 2 {
		t.Fatalf("user messages %q in %d turns", got, len(d.Turns))
	}
}

func TestOutputSavedToTheSessionFolderReplacesItsPreview(t *testing.T) {
	const dir = ".claude/projects/example/session-big/"
	head := `{"sessionId":"session-big","cwd":"/Users/me/team/project","version":"2.1.0","timestamp":"2026-01-01T00:00:00Z","isSidechain":false,`
	preview := func(path string) string {
		return `<persisted-output>\nOutput too large (90KB). Full output saved to: ` + path + `\n\nPreview (first 2KB):\nfirst lines\n...\n</persisted-output>`
	}
	calls, results := "", ""
	for i, path := range []string{
		"/Users/me/.claude/projects/example/session-big/tool-results/full.txt",
		"/Users/me/.claude/projects/example/session-big/tool-results/gone.txt",
		"/Users/me/.claude/projects/other/session-x/tool-results/full.txt",
	} {
		id := string(rune('a' + i))
		calls += `{"type":"tool_use","id":"call-` + id + `","name":"Bash","input":{"command":"make"}},`
		results += head + `"type":"user","uuid":"r` + id + `","parentUuid":"a1","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"call-` + id + `","content":"` + preview(path) + `"}]}}` + "\n"
	}
	transcript := head + `"type":"user","uuid":"u1","parentUuid":null,"message":{"role":"user","content":"build it"}}` + "\n" +
		head + `"type":"assistant","uuid":"a1","parentUuid":"u1","message":{"id":"response-1","model":"claude-example","role":"assistant","content":[` + strings.TrimSuffix(calls, ",") + `],"stop_reason":"tool_use"}}` + "\n" + results
	c := providertest.FileCase{Name: "persisted", Files: map[string]string{
		dir[:len(dir)-1] + ".jsonl":                              transcript,
		dir + "tool-results/full.txt":                            "every line of the build output",
		".claude/projects/other/session-x/tool-results/full.txt": "another session's output",
	}}
	snap := providertest.Parse(t, factory, c)
	var got []string
	for _, it := range snap.Sessions[0].Items {
		if it.Kind == model.ItemToolResult {
			got = append(got, *it.Text)
		}
	}
	if len(got) != 3 || got[0] != "every line of the build output" || !strings.Contains(got[1], "Preview (first 2KB)") || !strings.Contains(got[2], "Preview (first 2KB)") {
		t.Fatalf("results %q", got)
	}
	var codes []string
	for _, d := range snap.Diagnostics {
		codes = append(codes, d.Key+"="+string(d.Code))
	}
	if strings.Join(codes, ",") != "persisted:call-b=bad_attachment,persisted:call-c=unsupported_attachment" {
		t.Fatalf("diagnostics %v", codes)
	}
}
