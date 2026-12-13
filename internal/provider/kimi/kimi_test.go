package kimi_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/kimi"
	"asx/internal/provider/providertest"
)

func factory(home string) provider.Provider { return kimi.New(home) }

const root = "Library/Application Support/kimi-desktop/daimon-share/daimon/runtime/kimi-code/home/sessions/wd_example_0000/"

const (
	workDirState = `{"title":"Explain the parser","isCustomTitle":false,"workDir":"/work/example","createdAt":"2026-01-01T01:00:00.000Z","updatedAt":"2026-01-01T01:30:01.000Z","custom":{"sessionKind":"conversation","conversationKey":"agent:main:conversation:key-main"}}`
	cwdState     = `{"id":"conv-future","title":"  Renamed by me  ","isCustomTitle":true,"cwd":"/work/example","createdAt":1767315600000,"updatedAt":1767315605000,"custom":{"sessionKind":"conversation","conversationKey":"agent:main:conversation:key-future"}}`
	mainRun      = `{"id":"ctitle-main","cwd":"/work/example","isCustomTitle":false,"custom":{"sessionKind":"conversation-title","runId":"agent:main:conversation:key-main"}}`
	futureRun    = `{"id":"ctitle-future","cwd":"/work/example","isCustomTitle":false,"custom":{"sessionKind":"conversation-title","runId":"agent:main:conversation:key-future"}}`
	strayRun     = `{"id":"ctitle-stray","cwd":"/work/example","custom":{"sessionKind":"conversation-title","runId":"agent:main:conversation:key-gone"}}`
)

func fixture(t testing.TB, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func session(id, wire, state string) map[string]string {
	return map[string]string{root + id + "/agents/main/wire.jsonl": wire, root + id + "/state.json": state}
}

func with(files ...map[string]string) map[string]string {
	all := map[string]string{}
	for _, f := range files {
		maps.Copy(all, f)
	}
	return all
}

func cases(t testing.TB) []providertest.FileCase {
	return []providertest.FileCase{
		{Name: "main", Files: with(session("conv-main", fixture(t, "main"), workDirState), session("ctitle-main", fixture(t, "title"), mainRun), session("ctitle-stray", fixture(t, "title"), strayRun))},
		{Name: "malformed", Files: session("conv-partial", fixture(t, "malformed"), workDirState)},
		{Name: "future", Files: with(session("conv-future", fixture(t, "future"), cwdState), session("ctitle-future", fixture(t, "title"), futureRun))},
	}
}

func isTitleRun(rel string) bool { return strings.Contains(rel, "/ctitle-") }

func conversationsOnly(cs []providertest.FileCase) []providertest.FileCase {
	var out []providertest.FileCase
	for _, c := range cs {
		files := maps.Clone(c.Files)
		maps.DeleteFunc(files, func(rel, _ string) bool { return isTitleRun(rel) })
		out = append(out, providertest.FileCase{Name: c.Name, Files: files})
	}
	return out
}

func TestFileContract(t *testing.T) {
	cs := cases(t)
	providertest.RunFile(t, factory, conversationsOnly(cs))
	for _, c := range cs {
		t.Run(c.Name+" golden", func(t *testing.T) {
			providertest.Golden(t, "testdata/"+c.Name+".golden.json", providertest.Parse(t, factory, c))
		})
	}
}

func TestCoverageAndCatalog(t *testing.T) {
	providertest.Coverage(t, factory, cases(t))
	providertest.Catalog(t, factory, cases(t), providertest.CatalogCheck{
		Catalog: kimi.Catalog,
		Applies: func(rel string) bool { return strings.HasSuffix(rel, "wire.jsonl") && !isTitleRun(rel) },
		Unknown: []string{"future.thing", "context.append_loop_event/compaction.begin"},
	})
}

func TestTurnsToolsAndUsageFollowTheWireEvents(t *testing.T) {
	d := providertest.Parse(t, factory, cases(t)[0]).Sessions[0]
	want := []model.TurnEnd{model.TurnCompleted, model.TurnInterrupted, model.TurnCompleted, model.TurnOpen}
	if len(d.Turns) != len(want) {
		t.Fatalf("turns %+v", d.Turns)
	}
	for i, end := range want {
		if d.Turns[i].End != end {
			t.Errorf("turn %d ends %s, want %s", i, d.Turns[i].End, end)
		}
	}
	native := func(i int) string {
		if d.Turns[i].NativeID == nil {
			return ""
		}
		return *d.Turns[i].NativeID
	}
	if native(0) != "turn-one" || native(1) != "turn-two" || native(2) != "turn-three" || native(3) != "turn-four" {
		t.Errorf("turn ids %q %q %q %q", native(0), native(1), native(2), native(3))
	}
	if d.Turns[0].Model == nil || *d.Turns[0].Model != "kimi-example-model" || d.Turns[2].Model == nil || *d.Turns[2].Model != "kimi-other-model" {
		t.Errorf("models %v %v", d.Turns[0].Model, d.Turns[2].Model)
	}
	if !d.Turns[2].StartedAt.Equal(time.Date(2026, 1, 1, 1, 20, 0, 0, time.UTC)) || d.Turns[0].EndedAt == nil || !d.Turns[0].EndedAt.Equal(time.UnixMilli(1767229210000)) {
		t.Errorf("times %v %v", d.Turns[2].StartedAt, d.Turns[0].EndedAt)
	}
	var kinds []string
	for _, it := range d.Items {
		if it.TurnSeq <= 1 {
			kinds = append(kinds, string(it.Kind))
		}
	}
	if strings.Join(kinds, ",") != "user_message,reasoning,assistant_message,tool_call,tool_result,tool_call,tool_result,assistant_message,user_message,tool_call,user_message" {
		t.Errorf("items %v", kinds)
	}
	if len(d.ToolCalls) != 3 || d.ToolCalls[0].OK == nil || !*d.ToolCalls[0].OK || d.ToolCalls[1].OK == nil || *d.ToolCalls[1].OK || d.ToolCalls[2].ResultItemSeq != nil {
		t.Errorf("tool calls %+v", d.ToolCalls)
	}
	if len(d.Usage) != 3 || *d.Usage[0].InputTokens != 100 || *d.Usage[1].CacheRead != 400 || *d.Usage[1].CacheWrite != 10 || d.Usage[1].Key != "msg-2" {
		t.Errorf("usage %+v", d.Usage)
	}
	if d.Session.Cwd == nil || *d.Session.Cwd != "/work/example" {
		t.Errorf("cwd %v title %v", d.Session.Cwd, d.Title)
	}
}

func TestUnknownRecordsAndReasonsAreDiagnosed(t *testing.T) {
	snap := providertest.Parse(t, factory, cases(t)[2])
	d := snap.Sessions[0]
	if len(d.Turns) != 1 || d.Turns[0].End != model.TurnUnknown || d.Session.Cwd == nil || *d.Session.Cwd != "/work/example" {
		t.Errorf("session %+v turns %+v", d.Session, d.Turns)
	}
	keys := map[string]bool{}
	for _, diag := range snap.Diagnostics {
		keys[diag.Key] = diag.Code == model.DiagnosticUnknownRecord
	}
	for _, key := range []string{"kind:future.thing", "kind:context.append_loop_event/compaction.begin", "kind:input/image", "kind:part/image", "kind:finish/max_tokens", "kind:turn_ended/failed"} {
		if !keys[key] {
			t.Errorf("missing %s in %v", key, keys)
		}
	}
}

func TestProjectComesFromSessionState(t *testing.T) {
	home := t.TempDir()
	write := func(path, data string) {
		full := filepath.Join(home, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range session("conv-main", fixture(t, "main"), workDirState) {
		write(path, data)
	}
	write(root+"conv-lost/agents/main/wire.jsonl", fixture(t, "main"))
	write(root+"conv-bad/agents/main/wire.jsonl", fixture(t, "main"))
	write(root+"conv-bad/state.json", "{")
	write(root+"conv-typed/agents/main/wire.jsonl", fixture(t, "main"))
	write(root+"conv-typed/state.json", `{"workDir":7}`)
	p := kimi.New(home)
	ref := func(id string) model.SourceRef {
		return model.SourceRef{Agent: kimi.Agent, Path: filepath.Join(home, root+id+"/agents/main/wire.jsonl")}
	}
	got, err := p.Identify(context.Background(), ref("conv-main"))
	if err != nil || got.Cwd != "/work/example" || got.Session.NativeID != "conv-main" {
		t.Errorf("identify %+v %v", got, err)
	}
	for _, id := range []string{"conv-lost", "conv-bad", "conv-typed"} {
		if _, err := p.Identify(context.Background(), ref(id)); !errors.Is(err, provider.ErrProjectUnknown) {
			t.Errorf("%s: %v", id, err)
		}
	}
	if _, err := p.Identify(context.Background(), model.SourceRef{Agent: kimi.Agent, Path: filepath.Join(home, root+"conv-main/state.json")}); !errors.Is(err, provider.ErrProjectUnknown) {
		t.Errorf("state files have no project: %v", err)
	}
	if _, err := p.Identify(context.Background(), model.SourceRef{Agent: kimi.Agent, Path: filepath.Join(home, root+"ctitle-main/agents/main/wire.jsonl")}); !errors.Is(err, provider.ErrProjectUnknown) {
		t.Errorf("title runs have no project: %v", err)
	}
	if r := p.Route(filepath.Join(home, root+"conv-main/agents/main/tasks/bash-1.json")); len(r.Refs) != 0 {
		t.Errorf("task files are not sources: %+v", r)
	}
}

func TestTitleRunsNameTheirConversationAndAreNotSessions(t *testing.T) {
	snap := providertest.Parse(t, factory, cases(t)[0])
	if len(snap.Sessions) != 1 || snap.Sessions[0].Session.Key.NativeID != "conv-main" {
		t.Fatalf("sessions %+v", snap.Sessions)
	}
	if d := snap.Sessions[0]; d.Title == nil || *d.Title != "Parser walkthrough" {
		t.Errorf("title %v", d.Title)
	}
}

func TestCustomTitleWinsOverTheTitleRun(t *testing.T) {
	snap := providertest.Parse(t, factory, cases(t)[2])
	if len(snap.Sessions) != 1 {
		t.Fatalf("sessions %+v", snap.Sessions)
	}
	if d := snap.Sessions[0]; d.Title == nil || *d.Title != "Renamed by me" {
		t.Errorf("title %v", d.Title)
	}
}

func TestInjectedMetaLineIsRemovedOnlyFromThePromptStart(t *testing.T) {
	d := providertest.Parse(t, factory, cases(t)[0]).Sessions[0]
	var prompts []string
	for _, it := range d.Items {
		if it.Kind == model.ItemUserMessage && it.Text != nil {
			prompts = append(prompts, *it.Text)
		}
	}
	if len(prompts) != 5 || prompts[0] != "Explain the parser" || prompts[4] != "Summarize <meta awareness=\"low\" />\nas written" {
		t.Errorf("prompts %q", prompts)
	}
}
