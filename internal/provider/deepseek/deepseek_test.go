package deepseek_test

import (
	"context"
	"encoding/json"
	"errors"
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
		{Name: "main", Files: session("session-main", providertest.Fixture(t, "main")), Encode: frames},
		{Name: "malformed", Files: session("session-partial", providertest.Fixture(t, "malformed")), Encode: frames},
		{Name: "future", Files: session("session-future", providertest.Fixture(t, "future")), Encode: frames},
	}
}

const (
	objects     = ".dsh/attachments/v1/objects/"
	shotDigest  = "4c4b6a3be1314ab86138bef4314dde022e600960d8689a2c8f8631802d20dab6"
	shotContent = "\x89PNG\r\n\x1a\n"
)

func imageCase(t testing.TB) providertest.FileCase {
	files := session("session-image", string(frames([]byte(providertest.Fixture(t, "image")))))
	files[objects+shotDigest[:2]+"/"+shotDigest] = shotContent
	files[objects+"00/0000000000000000000000000000000000000000000000000000000000000000"] = "tampered"
	return providertest.FileCase{Name: "image", Files: files}
}

func TestSuite(t *testing.T) {
	cs := cases(t)
	golden := append(cases(t), imageCase(t))
	providertest.Suite{New: factory, Contract: cs, Golden: golden, Coverage: golden, Catalog: &providertest.CatalogCheck{
		Catalog: deepseek.Catalog,
		Applies: func(rel string) bool { return strings.HasSuffix(rel, ".jsonl.zstd") },
		Unknown: []string{"future/thing"},
	}}.Run(t)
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
	for _, key := range []string{"kind:future/thing", "kind:user_source/memory-context", "kind:part/image", "kind:turn_end/aborted"} {
		if codes[key] != model.DiagnosticUnknownRecord {
			t.Errorf("missing %s in %v", key, codes)
		}
	}
	if codes["attachment:m-1:1"] != model.DiagnosticBadAttachment {
		t.Errorf("an image without an attachment reference is a bad attachment: %v", codes)
	}
	if codes["session_id"] != model.DiagnosticIdentityConflict {
		t.Errorf("header id mismatch not diagnosed: %v", codes)
	}
}

func TestUserImagesAreReadFromTheContentAddressedObjectStore(t *testing.T) {
	snap := providertest.Parse(t, factory, imageCase(t))
	d := snap.Sessions[0]
	if len(d.Attachments) != 1 {
		t.Fatalf("attachments %+v", d.Attachments)
	}
	a := d.Attachments[0]
	if a.TurnSeq != 0 || a.ItemSeq != 0 || a.Index != 0 || a.Kind != model.AttachmentImage || a.MediaType != "image/png" || a.Name == nil || *a.Name != "shot.png" || string(a.Data) != shotContent || a.Bytes != int64(len(shotContent)) {
		t.Errorf("attachment %+v", a)
	}
	codes := map[string]model.DiagnosticCode{}
	for _, diag := range snap.Diagnostics {
		codes[diag.Key] = diag.Code
	}
	want := map[string]model.DiagnosticCode{
		"attachment:m-1:2": model.DiagnosticBadAttachment,
		"attachment:m-1:3": model.DiagnosticBadAttachment,
		"attachment:m-1:4": model.DiagnosticUnsupportedAttachment,
	}
	if len(codes) != len(want) {
		t.Errorf("diagnostics %v, want %v", codes, want)
	}
	for k, code := range want {
		if codes[k] != code {
			t.Errorf("diagnostic %s = %q, want %q", k, codes[k], code)
		}
	}
}

func TestAFrameStillBeingWrittenIsLeftForLater(t *testing.T) {
	whole := frames([]byte(providertest.Fixture(t, "malformed")))
	last := frames([]byte(providertest.Fixture(t, "malformed")[strings.LastIndex(strings.TrimSuffix(providertest.Fixture(t, "malformed"), "\n"), "\n")+1:]))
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

func TestToolDurationsWhoseResultNeverArrivesAreNotCarriedIntoLaterTurns(t *testing.T) {
	log := strings.Join([]string{
		`{"type":"session","version":4,"id":"session-lost","createdAt":1767229200000,"cwd":"/work/example"}`,
		`{"type":"turn/start","seq":1,"time":1767229201000,"data":{"turn":1}}`,
		`{"type":"tool/call","seq":2,"time":1767229201001,"data":{"turn":1,"step":1,"callId":"call-1","name":"bash","arguments":"{}"}}`,
		`{"type":"job/settled","seq":3,"time":1767229201020,"data":{"jobId":"bash-1","kind":"bash","startedAt":1767229201002,"finishedAt":1767229201018,"status":"completed","toolCall":{"callId":"call-1","rootCallId":"call-1"}}}`,
		`{"type":"job/settled","seq":4,"time":1767229201021,"data":{"jobId":"bash-2","kind":"bash","startedAt":1767229201002,"finishedAt":1767229201019,"status":"completed","toolCall":{"callId":"call-other","rootCallId":"call-other"}}}`,
		`{"type":"turn/end","seq":5,"time":1767229202000,"data":{"turn":1,"reason":{"kind":"completed"}}}`,
		`{"type":"turn/start","seq":6,"time":1767229203000,"data":{"turn":2}}`,
		``,
	}, "\n")
	home := providertest.WriteHome(t, session("session-lost", string(frames([]byte(log)))))
	ref := model.SourceRef{Agent: deepseek.Agent, Path: filepath.Join(home, root+"session-lost/session.v4.jsonl.zstd")}
	res, err := deepseek.New(home).Parse(context.Background(), ref, nil, provider.Limits{MaxBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		State struct{ Durations map[string]int64 }
	}
	if err := json.Unmarshal(res.Next, &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.State.Durations) != 0 {
		t.Errorf("durations kept in the cursor: %v", envelope.State.Durations)
	}
}

func TestProjectComesFromTheSessionHeader(t *testing.T) {
	files := session("session-main", string(frames([]byte(providertest.Fixture(t, "main")))))
	files[root+"session-empty/session.v4.jsonl.zstd"] = ""
	home := providertest.WriteHome(t, files)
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
