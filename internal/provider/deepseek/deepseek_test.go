package deepseek_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/deepseek"
	"asx/internal/provider/providertest"
)

func factory(home string) provider.Provider { return deepseek.New(home) }

const root = ".dsh/sessions/--work-example--/"

func fixture(t testing.TB, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func frames(plain []byte) []byte {
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		panic(err)
	}
	defer enc.Close()
	var out []byte
	for _, line := range strings.SplitAfter(string(plain), "\n") {
		if line != "" {
			out = enc.EncodeAll([]byte(line), out)
		}
	}
	return out
}

func session(id, log string) map[string]string {
	return map[string]string{root + id + "/session.v4.jsonl.zstd": log}
}

func cases(t testing.TB) []providertest.FileCase {
	return []providertest.FileCase{
		{Name: "main", Files: session("session-main", fixture(t, "main")), Encode: frames},
		{Name: "malformed", Files: session("session-partial", fixture(t, "malformed")), Encode: frames},
		{Name: "future", Files: session("session-future", fixture(t, "future")), Encode: frames},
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
		Catalog: deepseek.Catalog,
		Applies: func(rel string) bool { return strings.HasSuffix(rel, ".jsonl.zstd") },
		Unknown: []string{"future/thing"},
	})
}

func TestTurnsToolsAndUsageFollowTheSessionLog(t *testing.T) {
	d := providertest.Parse(t, factory, cases(t)[0]).Sessions[0]
	want := []model.TurnEnd{model.TurnCompleted, model.TurnError, model.TurnOpen}
	if len(d.Turns) != len(want) {
		t.Fatalf("turns %+v", d.Turns)
	}
	for i, end := range want {
		if d.Turns[i].End != end {
			t.Errorf("turn %d ends %s, want %s", i, d.Turns[i].End, end)
		}
		if d.Turns[i].NativeID == nil || *d.Turns[i].NativeID != string(rune('1'+i)) {
			t.Errorf("turn %d id %v", i, d.Turns[i].NativeID)
		}
	}
	if d.Turns[0].Model == nil || *d.Turns[0].Model != "deepseek-example" || d.Turns[1].Model == nil || *d.Turns[1].Model != "deepseek-other" {
		t.Errorf("models %v %v", d.Turns[0].Model, d.Turns[1].Model)
	}
	var kinds []string
	for _, it := range d.Items {
		if it.TurnSeq == 0 {
			kinds = append(kinds, string(it.Kind))
		}
	}
	if strings.Join(kinds, ",") != "user_message,reasoning,tool_call,tool_result,tool_call,tool_result,reasoning,assistant_message" {
		t.Errorf("items %v", kinds)
	}
	if len(d.ToolCalls) != 2 || d.ToolCalls[0].OK == nil || !*d.ToolCalls[0].OK || d.ToolCalls[1].OK == nil || *d.ToolCalls[1].OK {
		t.Fatalf("tool calls %+v", d.ToolCalls)
	}
	if d.ToolCalls[0].Duration == nil || *d.ToolCalls[0].Duration != 16*time.Millisecond || d.ToolCalls[1].Duration != nil {
		t.Errorf("durations %v %v", d.ToolCalls[0].Duration, d.ToolCalls[1].Duration)
	}
	if len(d.Usage) != 2 || *d.Usage[0].InputTokens != 100 || *d.Usage[1].CacheRead != 400 || *d.Usage[1].CacheWrite != 10 || d.Usage[1].Key != "a-2" {
		t.Errorf("usage %+v", d.Usage)
	}
	if d.Session.Cwd == nil || *d.Session.Cwd != "/work/example" || d.Title == nil || *d.Title != "Parser walkthrough" {
		t.Errorf("cwd %v title %v", d.Session.Cwd, d.Title)
	}
}

func TestInjectedContextAndQueuedCopiesAreNotUserInput(t *testing.T) {
	d := providertest.Parse(t, factory, cases(t)[0]).Sessions[0]
	var prompts []string
	for _, it := range d.Items {
		if it.Kind == model.ItemUserMessage && it.Text != nil {
			prompts = append(prompts, *it.Text)
		}
	}
	if strings.Join(prompts, "|") != "Explain the parser|Rename the type|Try again" {
		t.Errorf("prompts %q", prompts)
	}
}

func TestUnknownRecordsAndReasonsAreDiagnosed(t *testing.T) {
	snap := providertest.Parse(t, factory, cases(t)[2])
	d := snap.Sessions[0]
	if len(d.Turns) != 1 || d.Turns[0].End != model.TurnUnknown {
		t.Errorf("turns %+v", d.Turns)
	}
	codes := map[string]model.DiagnosticCode{}
	for _, diag := range snap.Diagnostics {
		codes[diag.Key] = diag.Code
	}
	for _, key := range []string{"kind:future/thing", "kind:user_source/memory-context", "kind:input/image", "kind:part/image", "kind:turn_end/aborted"} {
		if codes[key] != model.DiagnosticUnknownRecord {
			t.Errorf("missing %s in %v", key, codes)
		}
	}
	if codes["session_id"] != model.DiagnosticIdentityConflict {
		t.Errorf("header id mismatch not diagnosed: %v", codes)
	}
}

func TestAFrameStillBeingWrittenIsLeftForLater(t *testing.T) {
	whole := frames([]byte(fixture(t, "malformed")))
	last := frames([]byte(fixture(t, "malformed")[strings.LastIndex(strings.TrimSuffix(fixture(t, "malformed"), "\n"), "\n")+1:]))
	cut := whole[:len(whole)-len(last)/2]
	d := providertest.Parse(t, factory, providertest.FileCase{Name: "cut", Files: session("session-partial", string(cut))}).Sessions[0]
	if len(d.Turns) != 1 || len(d.Items) != 0 {
		t.Errorf("turns %+v items %+v", d.Turns, d.Items)
	}
	full := providertest.Parse(t, factory, providertest.FileCase{Name: "full", Files: session("session-partial", string(whole))}).Sessions[0]
	if len(full.Items) != 1 {
		t.Errorf("complete frames give items %+v", full.Items)
	}
}

func TestProjectComesFromTheSessionHeader(t *testing.T) {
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
	for path, data := range session("session-main", string(frames([]byte(fixture(t, "main"))))) {
		write(path, data)
	}
	write(root+"session-empty/session.v4.jsonl.zstd", "")
	p := deepseek.New(home)
	ref := func(id string) model.SourceRef {
		return model.SourceRef{Agent: deepseek.Agent, Path: filepath.Join(home, root+id+"/session.v4.jsonl.zstd")}
	}
	got, err := p.Identify(context.Background(), ref("session-main"))
	if err != nil || got.Cwd != "/work/example" || got.Session.NativeID != "session-main" {
		t.Errorf("identify %+v %v", got, err)
	}
	if _, err := p.Identify(context.Background(), ref("session-empty")); !errors.Is(err, provider.ErrProjectUnknown) {
		t.Errorf("empty log: %v", err)
	}
	if r := p.Route(filepath.Join(home, root+"session-main/session.lock")); len(r.Refs) != 0 {
		t.Errorf("lock files are not sources: %+v", r)
	}
}
