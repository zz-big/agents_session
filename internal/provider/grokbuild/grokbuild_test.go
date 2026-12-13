package grokbuild_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/grokbuild"
	"asx/internal/provider/providertest"
)

func factory(home string) provider.Provider { return grokbuild.New(home) }

const (
	native     = ".grok/agent-host-daemon/projects/"
	legacy     = ".cursor/projects/"
	mainPath   = native + "work-example/agent-transcripts/session-main/session-main.jsonl"
	childPath  = legacy + "work-example/agent-transcripts/session-main/subagents/session-worker.jsonl"
	futurePath = native + "work-example/agent-transcripts/session-future/session-future.jsonl"
	oldMain    = legacy + "empty-window/agent-transcripts/session-main/session-main.jsonl"
	oldOnly    = legacy + "work-example/agent-transcripts/session-old/session-old.jsonl"
	mainMeta   = ".grok/agent-host-daemon/sessions/session-main/meta.json"
	titleMeta  = `{"schemaVersion":1,"sessionId":"session-main","origin":"host-native","createdAtMs":1767229500000,"updatedAtMs":1767234600000,"title":"  Explain the parser  ","isArchived":false,"workspacePaths":["/work/example"]}`
)

func fixture(t testing.TB, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func cases(t testing.TB) []providertest.FileCase {
	return []providertest.FileCase{
		{Name: "main", Files: map[string]string{mainPath: fixture(t, "main"), mainMeta: titleMeta}},
		{Name: "child", Files: map[string]string{mainPath: fixture(t, "main"), childPath: fixture(t, "child")}},
		{Name: "malformed", Files: map[string]string{native + "work-example/agent-transcripts/session-partial/session-partial.jsonl": fixture(t, "malformed")}},
		{Name: "future", Files: map[string]string{futurePath: fixture(t, "future")}},
	}
}

func TestFileContract(t *testing.T) {
	cs := cases(t)
	providertest.RunFile(t, factory, cs)
	for _, c := range cs {
		t.Run(c.Name+" golden", func(t *testing.T) {
			providertest.Golden(t, "testdata/"+c.Name+".golden.json", providertest.Parse(t, factory, c))
		})
	}
}

func TestCoverageAndCatalog(t *testing.T) {
	providertest.Coverage(t, factory, cases(t))
	providertest.Catalog(t, factory, cases(t), providertest.CatalogCheck{
		Catalog: grokbuild.Catalog,
		Applies: func(string) bool { return true },
		Unknown: []string{"future_marker"},
	})
}

func TestTurnsEndByStatusAndPromptsComeFromTheUserQueryNotContextRecords(t *testing.T) {
	d := providertest.Parse(t, factory, cases(t)[0]).Sessions[0]
	want := []model.TurnEnd{model.TurnCompleted, model.TurnInterrupted, model.TurnError, model.TurnUnknown, model.TurnOpen}
	if len(d.Turns) != len(want) {
		t.Fatalf("turns %+v", d.Turns)
	}
	for i, end := range want {
		if d.Turns[i].End != end {
			t.Errorf("turn %d ends %s, want %s", i, d.Turns[i].End, end)
		}
	}
	var prompts []string
	calls := 0
	for _, it := range d.Items {
		if it.Kind == model.ItemUserMessage {
			prompts = append(prompts, *it.Text)
		}
		if it.Kind == model.ItemToolCall {
			calls++
		}
	}
	if strings.Join(prompts, "|") != "Explain the parser|Rename the type|Try again|Summarize|plain prompt without tags" {
		t.Errorf("prompts %q", prompts)
	}
	if calls != 3 || len(d.ToolCalls) != 3 || d.ToolCalls[0].ArgSummary == nil || *d.ToolCalls[0].ArgSummary != `{"path":"/work/example/src/parser.go","limit":40}` || d.ToolCalls[0].ResultItemSeq != nil {
		t.Errorf("tool calls %+v", d.ToolCalls)
	}
	start := time.Date(2026, 1, 1, 1, 5, 0, 0, time.UTC)
	if d.Turns[0].StartedAt == nil || !d.Turns[0].StartedAt.Equal(start) || !d.Session.StartedAt.Equal(start) || !d.Session.LastActiveAt.Equal(time.Date(2026, 1, 1, 2, 30, 0, 0, time.UTC)) {
		t.Errorf("times turn %v session %v..%v", d.Turns[0].StartedAt, d.Session.StartedAt, d.Session.LastActiveAt)
	}
	if !d.Turns[3].StartedAt.Equal(time.Date(2026, 1, 1, 2, 30, 0, 0, time.UTC)) {
		t.Errorf("context-only records lend the next prompt their latest time: %v", d.Turns[3].StartedAt)
	}
	if d.Turns[4].StartedAt != nil {
		t.Errorf("a prompt without a timestamp has no start: %v", d.Turns[4].StartedAt)
	}
	if d.Session.Cwd == nil || *d.Session.Cwd != "/work/example" {
		t.Errorf("cwd %v", d.Session.Cwd)
	}
}

func write(t *testing.T, files map[string]string) string {
	t.Helper()
	home := t.TempDir()
	for path, data := range files {
		full := filepath.Join(home, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func TestProjectComesFromToolPathsMatchingTheDirectoryName(t *testing.T) {
	home := write(t, map[string]string{mainPath: fixture(t, "main"), childPath: fixture(t, "child"), futurePath: fixture(t, "future")})
	p := grokbuild.New(home)
	ref := func(path string) model.SourceRef {
		return model.SourceRef{Agent: grokbuild.Agent, Path: filepath.Join(home, path)}
	}
	main, err := p.Identify(context.Background(), ref(mainPath))
	if err != nil || main.Cwd != "/work/example" || main.Session.NativeID != "session-main" || main.ParentID != "" {
		t.Errorf("main %+v %v", main, err)
	}
	child, err := p.Identify(context.Background(), ref(childPath))
	if err != nil || child.Cwd != "" || child.ParentID != "session-main" || child.Session.NativeID != "session-worker" {
		t.Errorf("a subagent belongs to its parent: %+v %v", child, err)
	}
	if _, err := p.Identify(context.Background(), ref(futurePath)); !errors.Is(err, provider.ErrProjectUnknown) {
		t.Errorf("paths matching the name in two places leave the project unknown: %v", err)
	}
}

func TestUnknownRecordsBlocksAndStatusesAreDiagnosed(t *testing.T) {
	snap := providertest.Parse(t, factory, cases(t)[3])
	d := snap.Sessions[0]
	if len(d.Turns) != 1 || d.Turns[0].End != model.TurnUnknown || !d.Turns[0].StartedAt.Equal(time.Date(2026, 1, 3, 4, 30, 0, 0, time.UTC)) {
		t.Errorf("turn %+v", d.Turns)
	}
	if d.Session.Cwd != nil {
		t.Errorf("ambiguous project resolved to %s", *d.Session.Cwd)
	}
	keys := map[string]model.DiagnosticCode{}
	for _, diag := range snap.Diagnostics {
		keys[diag.Key] = diag.Code
	}
	for _, key := range []string{"kind:future_marker", "kind:content/image", "kind:content/thinking", "kind:turn_ended/paused"} {
		if keys[key] != model.DiagnosticUnknownRecord {
			t.Errorf("missing %s in %v", key, keys)
		}
	}
}

func TestMigratedSessionsAreReadOnlyFromTheGrokBuildDirectory(t *testing.T) {
	home := write(t, map[string]string{mainPath: fixture(t, "main"), oldMain: fixture(t, "child"), childPath: fixture(t, "child"), oldOnly: fixture(t, "child")})
	p := grokbuild.New(home)
	ref := func(path string) model.SourceRef {
		return model.SourceRef{Agent: grokbuild.Agent, Path: filepath.Join(home, path)}
	}
	inv, err := p.Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, u := range inv.Units {
		got = append(got, strings.TrimPrefix(u.Ref.Path, home+"/"))
	}
	if strings.Join(got, "|") != strings.Join([]string{mainPath, childPath, oldOnly}, "|") {
		t.Errorf("units %q", got)
	}
	if len(inv.Watch) != 2 || inv.Watch[0] != filepath.Join(home, ".grok/agent-host-daemon") || inv.Watch[1] != filepath.Join(home, legacy[:len(legacy)-1]) {
		t.Errorf("watch %q", inv.Watch)
	}
	if r := p.Route(filepath.Join(home, oldMain)); len(r.Refs) != 0 || r.Rescan {
		t.Errorf("a migrated legacy copy routes nowhere: %+v", r)
	}
	if r := p.Route(filepath.Join(home, mainPath)); len(r.Refs) != 2 || r.Refs[0] != ref(mainPath) || r.Refs[1] != ref(oldMain) {
		t.Errorf("the native copy routes with its legacy copy so that it is dropped: %+v", r)
	}
	if r := p.Route(filepath.Join(home, oldOnly)); len(r.Refs) != 1 || r.Refs[0] != ref(oldOnly) {
		t.Errorf("an unmigrated legacy session routes to itself: %+v", r)
	}
	if _, err := p.Stat(context.Background(), ref(oldMain)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a migrated legacy copy is gone: %v", err)
	}
	for _, path := range []string{mainPath, childPath, oldOnly} {
		if _, err := p.Stat(context.Background(), ref(path)); err != nil {
			t.Errorf("stat %s: %v", path, err)
		}
	}
}

func TestDetectFindsEitherDirectory(t *testing.T) {
	for name, files := range map[string]map[string]string{"native": {mainPath: "{}\n"}, "legacy": {oldOnly: "{}\n"}} {
		d, err := grokbuild.New(write(t, files)).Detect(context.Background())
		if err != nil || !d.Installed || !strings.HasSuffix(d.DataDir, ".grok/agent-host-daemon") {
			t.Errorf("%s: %+v %v", name, d, err)
		}
	}
	if d, err := grokbuild.New(t.TempDir()).Detect(context.Background()); err != nil || d.Installed {
		t.Errorf("empty home: %+v %v", d, err)
	}
}

func TestSessionTitlesComeFromGrokBuildMetadata(t *testing.T) {
	snap := providertest.Parse(t, factory, cases(t)[0])
	title := snap.Sessions[0].Title
	if title == nil || *title != "Explain the parser" {
		t.Fatalf("title %+v", title)
	}
	home := write(t, map[string]string{
		".grok/agent-host-daemon/sessions/session-bad/meta.json":        "{",
		".grok/agent-host-daemon/sessions/session-other/meta.json":      `{"sessionId":"session-main","title":"Elsewhere"}`,
		".grok/agent-host-daemon/sessions/session-blank/meta.json":      `{"sessionId":"session-blank","title":" "}`,
		".grok/agent-host-daemon/sessions/session-blank/session.sqlite": "",
	})
	p := grokbuild.New(home)
	inv, err := p.Inventory(context.Background())
	if err != nil || len(inv.Units) != 3 {
		t.Fatalf("units %+v %v", inv.Units, err)
	}
	want := map[string]model.DiagnosticCode{"session-bad": model.DiagnosticBadRecord, "session-other": model.DiagnosticIdentityConflict, "session-blank": ""}
	for _, u := range inv.Units {
		if u.Mode != provider.Annotation {
			t.Errorf("%s mode %v", u.Ref.Path, u.Mode)
		}
		res, err := p.Parse(context.Background(), u.Ref, nil, provider.Limits{MaxBytes: 1 << 20})
		if err != nil || len(res.Batch.Titles) != 0 {
			t.Errorf("%s: %+v %v", u.Ref.Path, res.Batch, err)
		}
		code := model.DiagnosticCode("")
		if len(res.Batch.Diagnostics) == 1 {
			code = res.Batch.Diagnostics[0].Code
		}
		if id := filepath.Base(filepath.Dir(u.Ref.Path)); code != want[id] {
			t.Errorf("%s diagnostic %q, want %q", id, code, want[id])
		}
	}
	if r := p.Route(filepath.Join(home, ".grok/agent-host-daemon/sessions/session-blank/session.sqlite")); len(r.Refs) != 0 || r.Rescan {
		t.Errorf("the session database is not a source: %+v", r)
	}
}
