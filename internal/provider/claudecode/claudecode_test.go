package claudecode_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/claudecode"
	"asx/internal/provider/providertest"
)

func factory(home string) provider.Provider { return claudecode.New(home) }

const mainPath = ".claude/projects/example/session-main.jsonl"
const childPath = ".claude/projects/example/session-main/subagents/agent-worker.jsonl"

func cases(t testing.TB) []providertest.FileCase {
	return []providertest.FileCase{
		{Name: "main", Files: map[string]string{mainPath: providertest.Fixture(t, "main")}},
		{Name: "child", Files: map[string]string{mainPath: providertest.Fixture(t, "main"), childPath: providertest.Fixture(t, "child")}},
		{Name: "malformed", Files: map[string]string{".claude/projects/example/session-partial.jsonl": providertest.Fixture(t, "malformed")}},
	}
}
func TestSessionSemantics(t *testing.T) {
	d := providertest.Parse(t, factory, cases(t)[0]).Sessions[0]
	if len(d.Turns) != 4 {
		t.Fatalf("turns %d", len(d.Turns))
	}
	for i, want := range []model.TurnEnd{model.TurnCompleted, model.TurnUnknown, model.TurnInterrupted, model.TurnCompleted} {
		if d.Turns[i].End != want {
			t.Errorf("turn %d: got %s want %s", i, d.Turns[i].End, want)
		}
	}
	var prompts, answers []string
	var compactions int
	var reasoning bool
	for _, item := range d.Items {
		if item.Kind == model.ItemCompaction {
			compactions++
		}
		if item.Kind == model.ItemReasoning && item.Text != nil && *item.Text == "Check ordering" {
			reasoning = true
		}
		if item.Kind == model.ItemUserMessage {
			prompts = append(prompts, *item.Text)
		}
		if item.Kind == model.ItemAssistantMessage {
			answers = append(answers, *item.Text)
		}
	}
	if strings.Join(prompts, "|") != "Explain the parser|Second prompt|Third prompt|Last prompt" {
		t.Fatalf("prompts %+v", prompts)
	}
	if strings.Join(answers, "|") != "Same answer|Same answer|Work in progress|Finished" {
		t.Fatalf("answers %+v", answers)
	}
	if compactions != 2 || !reasoning {
		t.Fatal("compaction or thinking lost")
	}
	if len(d.Items) != 16 {
		t.Fatalf("items %d", len(d.Items))
	}
	if len(d.Usage) != 4 {
		t.Fatalf("usage %+v", d.Usage)
	}
	var total int64
	for _, u := range d.Usage {
		if u.OutputTokens != nil {
			total += *u.OutputTokens
		}
		if u.Key == "response-4" && (u.InputTokens != nil || u.CacheWrite != nil) {
			t.Fatal("missing tokens became zero")
		}
	}
	if total != 24 {
		t.Fatalf("output %d want 24", total)
	}
	if len(d.ToolCalls) != 3 {
		t.Fatalf("calls %+v", d.ToolCalls)
	}
	for _, call := range d.ToolCalls {
		switch *call.NativeID {
		case "call-x":
			if call.ResultItemSeq == nil || *call.ResultItemSeq != 6 || call.OK == nil || !*call.OK {
				t.Fatalf("x %+v", call)
			}
		case "call-y":
			if call.ResultItemSeq == nil || *call.ResultItemSeq != 5 || call.OK == nil || *call.OK {
				t.Fatalf("y %+v", call)
			}
		case "call-pending":
			if call.ResultItemSeq != nil || call.OK != nil {
				t.Fatalf("pending %+v", call)
			}
		default:
			t.Fatalf("unexpected call %+v", call)
		}
	}
	if d.Title == nil || *d.Title != "Claude final name" {
		t.Fatalf("title %v", d.Title)
	}
	if d.Session.Repo != nil || d.Session.RepoID != nil {
		t.Fatal("invented repo")
	}
}
func TestSubagentIdentity(t *testing.T) {
	snapshot := providertest.Parse(t, factory, cases(t)[1])
	if len(snapshot.Sessions) != 2 {
		t.Fatalf("sessions %+v", snapshot.Sessions)
	}
	for _, d := range snapshot.Sessions {
		if d.Session.Key.NativeID == "session-main/agent-worker" {
			if d.Session.ParentID == nil || *d.Session.ParentID != "session-main" || len(d.Turns) != 1 || d.Turns[0].End != model.TurnCompleted || len(d.Items) != 2 {
				t.Fatalf("child %+v", d)
			}
			return
		}
	}
	t.Fatal("missing child")
}
func TestLongLine(t *testing.T) {
	value := strings.Repeat("x", (1<<20)+7)
	content := `{"type":"user","sessionId":"long","uuid":"long-u","message":{"content":"` + value + `"}}` + "\n"
	c := providertest.FileCase{Name: "long", Files: map[string]string{".claude/projects/example/long.jsonl": content}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	d := providertest.Parse(t, factory, c).Sessions[0]
	if len(d.Items) != 1 || d.Items[0].Text == nil || *d.Items[0].Text != value {
		t.Fatal("long prompt truncated")
	}
}
func TestDetectionAndSourceBoundaries(t *testing.T) {
	home := t.TempDir()
	p := claudecode.New(home)
	ctx := context.Background()
	if d, err := p.Detect(ctx); err != nil || d.Installed {
		t.Fatalf("missing install %+v %v", d, err)
	}
	files := map[string]string{mainPath: providertest.Fixture(t, "main"), childPath: providertest.Fixture(t, "child"), ".claude/projects/example/session-main/tool-results/private.jsonl": "secret", ".claude/settings.json": "secret"}
	for name, data := range files {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if d, err := p.Detect(ctx); err != nil || !d.Installed || d.Version == nil || *d.Version != "2.1.0" {
		t.Fatalf("detection %+v %v", d, err)
	}
	inv, err := p.Inventory(ctx)
	if err != nil || len(inv.Units) != 2 {
		t.Fatalf("sources %+v %v", inv, err)
	}
	for _, name := range []string{".claude/projects/../outside.jsonl", ".claude/projects/example/session-main/tool-results/private.jsonl", ".claude/settings.json", ".claude/projects/example/session-main/subagents/agent-.jsonl"} {
		if r := p.Route(filepath.Join(home, name)); len(r.Refs) != 0 {
			t.Errorf("accepted %s", name)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.Inventory(canceled); err == nil {
		t.Fatal("discovery ignored cancellation")
	}
	if _, err := p.Parse(canceled, inv.Units[0].Ref, nil, provider.Limits{}); err == nil {
		t.Fatal("parse ignored cancellation")
	}
}

func TestLegacyBlocksAndLateEvents(t *testing.T) {
	c := providertest.FileCase{Name: "legacy", Files: map[string]string{".claude/projects/example/legacy.jsonl": providertest.Fixture(t, "legacy")}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	snap := providertest.Parse(t, factory, c)
	d := snap.Sessions[0]
	if !onlyUnknownKind(snap.Diagnostics, "future-metadata") || len(d.Turns) != 2 || len(d.Items) != 9 || len(d.Usage) != 2 {
		t.Fatalf("legacy %+v", snap)
	}
	for _, turn := range d.Turns {
		if turn.End != model.TurnCompleted {
			t.Fatalf("late end %+v", turn)
		}
	}
	if d.Items[1].Text == nil || d.Items[2].Text == nil || *d.Items[1].Text != *d.Items[2].Text {
		t.Fatal("equal distinct blocks dropped")
	}
	call := d.ToolCalls[0]
	if call.ResultItemSeq == nil || *call.ResultItemSeq != 4 || call.TurnSeq != 0 {
		t.Fatalf("late link %+v", call)
	}
	if d.Items[7].Kind != model.ItemReasoning || d.Items[7].Text != nil || d.Items[7].Bytes != 4 {
		t.Fatalf("redacted thinking %+v", d.Items[7])
	}
	if d.Usage[0].OutputTokens == nil || *d.Usage[0].OutputTokens != 3 || d.Usage[0].TurnSeq != 0 {
		t.Fatalf("late usage %+v", d.Usage)
	}
	providertest.Golden(t, "testdata/legacy.golden.json", snap)
}

func TestMalformedAndPartialRecords(t *testing.T) {
	snap := providertest.Parse(t, factory, cases(t)[2])
	if len(snap.Diagnostics) != 1 || snap.Diagnostics[0].Key != "0" || len(snap.Sessions) != 1 || len(snap.Sessions[0].Items) != 1 || snap.Sessions[0].Turns[0].End != model.TurnOpen {
		t.Fatalf("partial %+v", snap)
	}
}

func TestBlockUpdatesAndPromptWhitespace(t *testing.T) {
	content := `{"type":"user","uuid":"u-a","message":{"content":"  Keep whitespace\n"}}
{"type":"assistant","uuid":"a-a","message":{"content":[{"type":"text","text":"Draft"}]}}
{"type":"user","uuid":"u-b","message":{"content":"Next prompt"}}
{"type":"assistant","uuid":"a-a","message":{"content":[{"type":"text","text":"Final"}]}}
`
	c := providertest.FileCase{Name: "updates", Files: map[string]string{mainPath: content}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	d := providertest.Parse(t, factory, c).Sessions[0]
	if len(d.Items) != 3 || *d.Items[0].Text != "  Keep whitespace\n" || *d.Items[1].Text != "Final" || d.Items[1].TurnSeq != 0 {
		t.Fatalf("updates %+v", d.Items)
	}
}

func TestSubagentKeysAreScopedToParent(t *testing.T) {
	child := providertest.Fixture(t, "child")
	c := providertest.FileCase{Name: "scoped", Files: map[string]string{
		childPath: child,
		".claude/projects/example/another-parent/subagents/agent-worker.jsonl": strings.ReplaceAll(child, "session-main", "another-parent"),
	}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	snap := providertest.Parse(t, factory, c)
	if len(snap.Sessions) != 2 {
		t.Fatalf("sessions %+v", snap.Sessions)
	}
	for _, d := range snap.Sessions {
		if d.Session.ParentID == nil || d.Session.Key.NativeID != *d.Session.ParentID+"/agent-worker" || len(d.Items) != 2 {
			t.Fatalf("identity %+v", d)
		}
	}
}

func TestOrphanResponseHasUnknownStart(t *testing.T) {
	c := providertest.FileCase{Name: "orphan", Files: map[string]string{mainPath: `{"type":"assistant","uuid":"orphan-a","message":{"id":"orphan-response","content":[{"type":"text","text":"Imported answer"}],"usage":{"output_tokens":0},"stop_reason":"end_turn"}}` + "\n"}}
	d := providertest.Parse(t, factory, c).Sessions[0]
	if len(d.Turns) != 1 || d.Turns[0].StartedAt != nil || d.Turns[0].NativeID != nil || d.Turns[0].End != model.TurnCompleted || len(d.Items) != 1 || d.Items[0].Kind != model.ItemAssistantMessage || d.Usage[0].OutputTokens == nil || *d.Usage[0].OutputTokens != 0 {
		t.Fatalf("orphan %+v", d)
	}
}

func TestToolTextAndCursorAreBounded(t *testing.T) {
	value := strings.Repeat("x", 70<<10)
	content := `{"type":"user","uuid":"u-tool","message":{"content":"Read a file"}}` + "\n" +
		`{"type":"assistant","uuid":"a-tool","apiBlockIndex":0,"message":{"id":"tool-response","content":[{"type":"tool_use","id":"large-call","name":"Read","input":{"value":"` + value + `"}}]}}` + "\n"
	home := t.TempDir()
	path := filepath.Join(home, mainPath)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	p := claudecode.New(home)
	ref := p.Route(path).Refs[0]
	res, err := p.Parse(context.Background(), ref, nil, provider.Limits{})
	if err != nil || len(res.Batch.ToolCalls) != 1 {
		t.Fatalf("call %+v %v", res, err)
	}
	item := res.Batch.Items[1]
	if item.Text == nil || len(*item.Text) > 64<<10 || item.Bytes <= 64<<10 || res.Batch.ToolCalls[0].ArgSummary == nil || len(*res.Batch.ToolCalls[0].ArgSummary) > 512 {
		t.Fatal("unbounded tool text")
	}
	if len(res.Next) > 8192 || strings.Contains(string(res.Next), value) {
		t.Fatal("cursor retained a full tool body")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := f.WriteString(`{"type":"user","uuid":"result-tool","message":{"content":[{"type":"tool_result","tool_use_id":"large-call","content":"` + value + `"}]}}` + "\n")
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("append %v %v", writeErr, closeErr)
	}
	done, err := p.Parse(context.Background(), ref, res.Next, provider.Limits{})
	if err != nil || len(done.Batch.Items) != 1 || len(done.Batch.ToolCalls) != 1 {
		t.Fatalf("result %+v %v", done, err)
	}
	if done.Batch.Items[0].Bytes != int64(len(value)) || done.Batch.Items[0].Text == nil || len(*done.Batch.Items[0].Text) > 64<<10 || done.Batch.ToolCalls[0].ResultItemSeq == nil {
		t.Fatal("result lost length or linkage")
	}
}

func TestMainSidechainDoesNotChangeSession(t *testing.T) {
	content := providertest.Fixture(t, "main") + `{"type":"user","uuid":"side-u","sessionId":"unrelated","isSidechain":true,"cwd":"/Users/me/other","timestamp":"2027-01-01T00:00:00Z","message":{"content":"Sidechain prompt"}}` + "\n"
	c := providertest.FileCase{Name: "main-sidechain", Files: map[string]string{mainPath: content}}
	d := providertest.Parse(t, factory, c).Sessions[0]
	if len(d.Turns) != 4 || d.Session.Cwd == nil || *d.Session.Cwd != "/Users/me/team/project" || d.Session.LastActiveAt == nil || d.Session.LastActiveAt.Year() != 2026 {
		t.Fatalf("sidechain changed main session %+v", d.Session)
	}
}

func TestProjectNamedSubagentsIsStillMain(t *testing.T) {
	c := providertest.FileCase{Name: "project-name", Files: map[string]string{".claude/projects/subagents/session-main.jsonl": providertest.Fixture(t, "main")}}
	d := providertest.Parse(t, factory, c).Sessions[0]
	if d.Session.ParentID != nil || d.Session.Key.NativeID != "session-main" || len(d.Turns) != 4 {
		t.Fatalf("main path misclassified %+v", d.Session)
	}
}
func TestAttachmentsAreBackedUpOnTheirItems(t *testing.T) {
	d := providertest.Parse(t, factory, cases(t)[0]).Sessions[0]
	kinds := map[[2]int]model.ItemKind{}
	for _, item := range d.Items {
		kinds[[2]int{item.TurnSeq, item.Seq}] = item.Kind
	}
	type got struct {
		item  model.ItemKind
		kind  model.AttachmentKind
		media string
		name  string
		data  string
	}
	var all []got
	for _, a := range d.Attachments {
		name := ""
		if a.Name != nil {
			name = *a.Name
		}
		if a.Bytes != int64(len(a.Data)) {
			t.Errorf("attachment %+v: bytes %d for %d stored", a, a.Bytes, len(a.Data))
		}
		all = append(all, got{kinds[[2]int{a.TurnSeq, a.ItemSeq}], a.Kind, a.MediaType, name, string(a.Data)})
	}
	want := []got{
		{model.ItemToolResult, model.AttachmentImage, "image/jpeg", "", "\xff\xd8\xff\xe0"},
		{model.ItemUserMessage, model.AttachmentImage, "image/png", "", "\x89PNG\r\n\x1a\n"},
		{model.ItemUserMessage, model.AttachmentDocument, "text/plain", "notes.txt", "fake notes"},
	}
	if len(all) != len(want) {
		t.Fatalf("attachments %+v", all)
	}
	for i := range want {
		if all[i] != want[i] {
			t.Errorf("attachment %d: got %+v want %+v", i, all[i], want[i])
		}
	}
}

func TestUnusableAttachmentBlocksKeepTheTurnAndEachGetADiagnostic(t *testing.T) {
	content := `{"type":"user","uuid":"u1","cwd":"/Users/me/team/project","timestamp":"2026-01-01T00:00:00Z","message":{"content":[` +
		`{"type":"document","source":{"type":"url","url":"https://example.com/a.pdf"}},` +
		`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"%%%"}},` +
		`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"!!!"}},` +
		`{"type":"image"}]}}` + "\n"
	snap := providertest.Parse(t, factory, providertest.FileCase{Name: "unusable", Files: map[string]string{mainPath: content}})
	d := snap.Sessions[0]
	if len(d.Turns) != 1 || len(d.Items) != 1 || d.Items[0].Text == nil || *d.Items[0].Text != "" || len(d.Attachments) != 0 {
		t.Fatalf("turn %+v items %+v attachments %+v", d.Turns, d.Items, d.Attachments)
	}
	messages := map[string]int{}
	for _, diagnostic := range snap.Diagnostics {
		messages[diagnostic.Message]++
	}
	if messages[`unsupported attachment source "url"`] != 1 || messages["invalid base64 attachment data"] != 2 || messages["attachment without a source"] != 1 {
		t.Fatalf("diagnostics %+v", snap.Diagnostics)
	}
}

func TestSubagentsAreTitledWithTheDescriptionTheyWereLaunchedWith(t *testing.T) {
	meta := strings.TrimSuffix(childPath, ".jsonl") + ".meta.json"
	c := providertest.FileCase{Name: "titled-child", Files: map[string]string{
		mainPath:  providertest.Fixture(t, "main"),
		childPath: providertest.Fixture(t, "child"),
		meta:      `{"agentType":"Explore","description":"  Map the parser layout  ","toolUseId":"toolu_fake"}`,
	}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	snap := providertest.Parse(t, factory, c)
	titles := map[string]string{}
	for _, d := range snap.Sessions {
		if d.Title != nil {
			titles[d.Session.Key.NativeID] = *d.Title
		}
	}
	if titles["session-main/agent-worker"] != "Map the parser layout" || titles["session-main"] != "Claude final name" {
		t.Fatalf("titles %v", titles)
	}
	bad := providertest.FileCase{Name: "bad-meta", Files: map[string]string{mainPath: providertest.Fixture(t, "main"), childPath: providertest.Fixture(t, "child"), meta: `{broken`}}
	if diags := providertest.Parse(t, factory, bad).Diagnostics; len(diags) != 1 || diags[0].Code != model.DiagnosticBadRecord {
		t.Fatalf("diagnostics %+v", diags)
	}
}
