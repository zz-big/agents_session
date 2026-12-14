package codex_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/codex"
	"asx/internal/provider/providertest"
	"asx/internal/store/storetest"
	"asx/internal/testkit"
	"github.com/klauspost/compress/zstd"
)

func cases(t testing.TB) []providertest.FileCase {
	t.Helper()
	var cases []providertest.FileCase
	for _, name := range []string{"recent", "old", "subagent", "header"} {
		b, err := os.ReadFile("testdata/" + name + ".jsonl")
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, providertest.FileCase{Name: name, Files: map[string]string{".codex/sessions/2026/01/01/rollout-" + name + ".jsonl": string(b)}})
	}
	return cases
}
func factory(home string) provider.Provider { return codex.New(home) }

func indexCase(t testing.TB) providertest.FileCase {
	t.Helper()
	b, err := os.ReadFile("testdata/session_index.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return providertest.FileCase{Name: "index", Files: map[string]string{".codex/session_index.jsonl": string(b)}}
}

func externalImageCase(t testing.TB) providertest.FileCase {
	t.Helper()
	c := cases(t)[0]
	files := map[string]string{}
	for rel, data := range c.Files {
		files[rel] = strings.Replace(data, `"image_url":"data:image/png;base64,`, `"image_url":"https://example.com/a.png#`, 1)
	}
	return providertest.FileCase{Name: "external image", Files: files}
}

func TestSessionIndexTitles(t *testing.T) {
	c := cases(t)[0]
	for path, content := range indexCase(t).Files {
		c.Files[path] = content
	}
	snap := providertest.Parse(t, factory, c)
	if len(snap.Sessions) != 1 || snap.Sessions[0].Session.Key.NativeID != "session-main" {
		t.Fatalf("sessions %+v", snap.Sessions)
	}
	if got := snap.Sessions[0].Title; got == nil || *got != "Final name" {
		t.Fatalf("title = %v, want the latest entry", got)
	}
	var indexDiags int
	for _, d := range snap.Diagnostics {
		if strings.HasSuffix(d.Source.Path, "session_index.jsonl") {
			indexDiags++
		}
	}
	if indexDiags != 2 {
		t.Fatalf("index diagnostics = %d, want 2 (invalid JSON, empty id)", indexDiags)
	}
	p := codex.New(t.TempDir())
	if r := p.Route(filepath.Join(t.TempDir(), "session_index.jsonl")); len(r.Refs) != 0 {
		t.Fatal("an index outside the Codex root was accepted")
	}
}
func TestParseRejectsSourcesOutsideItsLayoutAsBroken(t *testing.T) {
	home := t.TempDir()
	p := codex.New(home)
	sessions := filepath.Join(home, ".codex", "sessions")
	for _, ref := range []model.SourceRef{
		{Agent: codex.Agent, Path: filepath.Join(home, "notes.jsonl")},
		{Agent: "claudecode", Path: filepath.Join(sessions, "rollout-a.jsonl")},
		{Agent: codex.Agent, Path: sessions + "/x/../rollout-a.jsonl"},
	} {
		if _, err := p.Parse(context.Background(), ref, nil, provider.Limits{}); !errors.Is(err, provider.ErrBroken) {
			t.Errorf("Parse(%v) error = %v, want ErrBroken", ref, err)
		}
	}
}

func TestSemanticsAndGolden(t *testing.T) {
	for _, c := range cases(t) {
		t.Run(c.Name, func(t *testing.T) {
			snap := providertest.Parse(t, factory, c)
			if len(snap.Sessions) != 1 {
				t.Fatalf("sessions %d", len(snap.Sessions))
			}
			d := snap.Sessions[0]
			users, assistants, tokens := 0, 0, int64(0)
			for _, v := range d.Items {
				if v.Kind == model.ItemUserMessage {
					users++
					if v.Text != nil && strings.Contains(*v.Text, "Injected") {
						t.Fatal("injected prompt")
					}
				}
				if v.Kind == model.ItemAssistantMessage {
					assistants++
				}
			}
			for _, u := range d.Usage {
				if u.OutputTokens != nil {
					tokens += *u.OutputTokens
				}
			}
			if assistants != 1 {
				t.Fatalf("assistant count %d", assistants)
			}
			switch c.Name {
			case "recent":
				if d.Session.RepoID != nil {
					t.Fatalf("repo id = %v, want nil from the provider", *d.Session.RepoID)
				}
				if d.Session.Repo == nil || *d.Session.Repo != "git@example.com:Team/Project.git" {
					t.Fatalf("raw repo = %v, want the recorded URL", d.Session.Repo)
				}
				for _, turn := range d.Turns {
					found := false
					for _, item := range d.Items {
						if item.TurnSeq == turn.Seq && item.Seq == 0 {
							found = item.Kind == model.ItemUserMessage
						}
					}
					if !found {
						t.Fatal("turn does not begin with a real user prompt")
					}
				}
				reasoning := 0
				for _, item := range d.Items {
					if item.Kind == model.ItemReasoning {
						reasoning++
						if item.Bytes != int64(len("Check the result")+len("FAKE_ENCRYPTED")) {
							t.Fatal("encrypted reasoning length lost")
						}
					}
				}
				if reasoning != 1 {
					t.Fatal("reasoning duplicated")
				}
				if len(d.Attachments) != 1 {
					t.Fatalf("user image attachments %+v", d.Attachments)
				}
				image := d.Attachments[0]
				for _, item := range d.Items {
					if item.TurnSeq == image.TurnSeq && item.Seq == image.ItemSeq && (item.Kind != model.ItemUserMessage || item.Text == nil || *item.Text != "Continue") {
						t.Fatalf("image belongs to %+v", item)
					}
				}
				if image.TurnSeq != 1 || image.Kind != model.AttachmentImage || image.MediaType != "image/png" || string(image.Data) != "\x89PNG\r\n\x1a\n" || image.Bytes != 8 {
					t.Fatalf("user image %+v", image)
				}
				if len(d.Turns) != 2 || users != 2 || d.Turns[0].End != model.TurnCompleted || d.Turns[1].End != model.TurnInterrupted || len(d.Usage) != 1 || tokens != 3 || len(d.ToolCalls) != 3 || len(snap.Diagnostics) != 1 {
					t.Fatalf("unexpected recent semantics: %+v", d)
				}
				for _, tool := range d.ToolCalls {
					if tool.NativeID == nil {
						t.Fatal("missing call id")
					}
					if *tool.NativeID == "call-pending" {
						if tool.OK != nil || tool.ResultItemSeq != nil {
							t.Fatal("pending result fabricated")
						}
						continue
					}
					if tool.ResultItemSeq == nil || tool.OK == nil {
						t.Fatal("missing result")
					}
					item := d.Items[*tool.ResultItemSeq]
					want := "success a"
					if *tool.NativeID == "call-b" {
						want = "failed b"
					}
					if item.Text == nil || *item.Text != want || *tool.OK != (*tool.NativeID == "call-a") {
						t.Fatalf("wrong tool association: %+v", tool)
					}
				}
			case "old":
				if users != 1 || len(d.Turns) != 1 || len(d.Usage) != 1 || tokens != 3 {
					t.Fatal("old semantics")
				}
			case "header":
				if d.Session.Key.NativeID != "header-child" || d.Session.ParentID == nil || *d.Session.ParentID != "inherited-parent" {
					t.Fatal("provisional metadata leaked or child identity lost")
				}
				if len(d.Turns) != 1 || d.Turns[0].StartedAt == nil || !d.Turns[0].StartedAt.Equal(time.Unix(1767312000, 0)) || d.Turns[0].EndedAt == nil || !d.Turns[0].EndedAt.Equal(time.Unix(1767312001, 0)) {
					t.Fatal("second timestamps misparsed")
				}
				if len(d.Items) != 2 || d.Items[0].At == nil || !d.Items[0].At.Equal(time.UnixMilli(1767312000123)) {
					t.Fatal("millisecond timestamp misparsed")
				}
				if len(d.Usage) != 1 || d.Usage[0].InputTokens != nil || d.Usage[0].CacheRead != nil || d.Usage[0].CacheWrite != nil || d.Usage[0].OutputTokens == nil || *d.Usage[0].OutputTokens != 0 {
					t.Fatal("unknown usage differs from a known zero")
				}
			case "subagent":
				if users != 1 || d.Session.ParentID == nil || *d.Session.ParentID != "session-main" {
					t.Fatal("parent association")
				}
			}
			providertest.Golden(t, "testdata/"+c.Name+".golden.json", snap)
		})
	}
}
func TestCompressedAndPlainReplacement(t *testing.T) {
	for _, c := range cases(t) {
		t.Run(c.Name, func(t *testing.T) {
			home := t.TempDir()
			p := codex.New(home)
			var plain, content string
			for path, data := range c.Files {
				plain = filepath.Join(home, path)
				content = data
			}
			if err := os.MkdirAll(filepath.Dir(plain), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(plain, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			s := testkit.TempStore(t)
			ref := p.Route(plain).Refs[0]
			providertest.Drain(t, p, ref, s)
			base := storetest.Dump(t, s)
			enc, err := zstd.NewWriter(nil)
			if err != nil {
				t.Fatal(err)
			}
			defer enc.Close()
			compressed := plain + ".zst"
			if err = os.WriteFile(compressed, enc.EncodeAll([]byte(content), nil), 0600); err != nil {
				t.Fatal(err)
			}
			ref = p.Route(compressed).Refs[0]
			other := testkit.TempStore(t)
			providertest.Drain(t, p, ref, other)
			got := storetest.Dump(t, other)
			for i := range got.Diagnostics {
				got.Diagnostics[i].Source.Path = strings.TrimSuffix(got.Diagnostics[i].Source.Path, ".zst")
			}
			if !reflect.DeepEqual(got, base) {
				t.Fatal("compressed differs")
			}
			if err = os.Remove(plain); err != nil {
				t.Fatal(err)
			}
			providertest.Drain(t, p, ref, s)
			list := storetest.Dump(t, s).Sessions
			if len(list) != 1 {
				t.Fatal("compression duplicated session")
			}
		})
	}
}
func TestLargeLine(t *testing.T) {
	c := cases(t)[1]
	for path, data := range c.Files {
		data = strings.Replace(data, "Old answer", strings.Repeat("x", (1<<20)+100), 1)
		c.Files[path] = data
	}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	snap := providertest.Parse(t, factory, c)
	for _, item := range snap.Sessions[0].Items {
		if item.Kind == model.ItemAssistantMessage {
			if item.Text == nil || len(*item.Text) != (1<<20)+100 || item.Bytes != (1<<20)+100 {
				t.Fatal("large assistant text truncated")
			}
		}
	}
}

func TestLongPromptAndToolOutputPolicy(t *testing.T) {
	c := cases(t)[0]
	for path, data := range c.Files {
		data = strings.Replace(data, "Explain this example", strings.Repeat("p", 70000), 1)
		data = strings.Replace(data, "success a", strings.Repeat("r", 70000), 1)
		c.Files[path] = data
	}
	snap := providertest.Parse(t, factory, c)
	promptFound, resultFound := false, false
	for _, item := range snap.Sessions[0].Items {
		if item.Kind == model.ItemUserMessage && item.TurnSeq == 0 {
			promptFound = true
			if item.Text == nil || len(*item.Text) != 70000 || item.Bytes != 70000 {
				t.Fatal("prompt was clipped")
			}
		}
		if item.Kind == model.ItemToolResult && item.Bytes == 70000 {
			resultFound = true
			if item.Text == nil || len(*item.Text) != 64<<10 {
				t.Fatal("tool output policy changed")
			}
		}
	}
	if !promptFound || !resultFound {
		t.Fatal("expected long records missing")
	}
}

func TestUsageStreamsAndLateItems(t *testing.T) {
	b, err := os.ReadFile("testdata/diverge.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	c := providertest.FileCase{Name: "diverge", Files: map[string]string{".codex/sessions/2026/01/02/rollout-diverge.jsonl": string(b)}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	d := providertest.Parse(t, factory, c).Sessions[0]

	var out int64
	keys := map[string]bool{}
	for _, u := range d.Usage {
		out += *u.OutputTokens
		keys[u.Key] = true
	}
	if out != 22 || len(d.Usage) != 3 || !keys["resp-1"] || !keys["resp-2"] || !keys["resp-3"] {
		t.Fatalf("usage: output %d over %d rows %v, want 22 over resp-1..3", out, len(d.Usage), keys)
	}

	if len(d.Turns) != 2 {
		t.Fatalf("turns = %d, want 2 (a late item must not open a turn)", len(d.Turns))
	}
	if d.Turns[0].End != model.TurnCompleted {
		t.Fatalf("first turn = %+v, want it to stay completed after a late abort", d.Turns[0])
	}
	if d.Turns[1].End != model.TurnCompleted || *d.Turns[1].NativeID != "turn-b" {
		t.Fatalf("second turn = %+v, want turn-b completed (a stray end for turn-a must not end it)", d.Turns[1])
	}
	byTurn := map[int][]model.ItemKind{}
	for _, it := range d.Items {
		if it.Seq != len(byTurn[it.TurnSeq]) {
			t.Fatalf("item seqs in turn %d are not contiguous: %+v", it.TurnSeq, it)
		}
		byTurn[it.TurnSeq] = append(byTurn[it.TurnSeq], it.Kind)
	}
	want0 := []model.ItemKind{model.ItemUserMessage, model.ItemAssistantMessage, model.ItemToolCall, model.ItemToolResult}
	want1 := []model.ItemKind{model.ItemUserMessage, model.ItemAssistantMessage}
	if !reflect.DeepEqual(byTurn[0], want0) || !reflect.DeepEqual(byTurn[1], want1) {
		t.Fatalf("items by turn = %v, want late command in turn 0", byTurn)
	}
	if len(d.ToolCalls) != 1 || d.ToolCalls[0].TurnSeq != 0 || d.ToolCalls[0].ResultItemSeq == nil || *d.ToolCalls[0].ResultItemSeq != 3 {
		t.Fatalf("tool calls = %+v, want the late call linked inside turn 0", d.ToolCalls)
	}
}

func TestTokenCountGapsFollowTotalGrowth(t *testing.T) {
	b, err := os.ReadFile("testdata/gap.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	c := providertest.FileCase{Name: "gap", Files: map[string]string{".codex/sessions/2026/01/03/rollout-gap.jsonl": string(b)}}
	providertest.RunFile(t, factory, []providertest.FileCase{c})
	d := providertest.Parse(t, factory, c).Sessions[0]
	var out int64
	for _, u := range d.Usage {
		out += *u.OutputTokens
	}
	if want := int64(5 + 10 + 4 + 2); out != want || len(d.Usage) != 4 {
		t.Fatalf("output tokens %d over %d rows, want %d over 4", out, len(d.Usage), want)
	}
}

func TestUserImagesWaitThroughDeveloperMessagesAndReplayedOnesAreDropped(t *testing.T) {
	developer := `{"timestamp":"2026-01-01T00:00:18Z","type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"fake instructions"}]}}`
	reply := `{"timestamp":"2026-01-01T00:00:18Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"replayed"}]}}`
	for _, tc := range []struct {
		name, between string
		attached      int
	}{{"developer message in between", developer, 1}, {"replayed history", reply, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			c := cases(t)[0]
			for path, data := range c.Files {
				lines := strings.Split(data, "\n")
				for i, line := range lines {
					if strings.Contains(line, `"input_image"`) {
						lines = append(lines[:i+1], append([]string{tc.between}, lines[i+1:]...)...)
						break
					}
				}
				c.Files[path] = strings.Join(lines, "\n")
			}
			snap := providertest.Parse(t, factory, c)
			if got := snap.Sessions[0].Attachments; len(got) != tc.attached {
				t.Fatalf("attachments %+v", got)
			}
			if len(snap.Diagnostics) != 1 {
				t.Fatalf("diagnostics %+v", snap.Diagnostics)
			}
		})
	}
}

func TestToolOutputImagesAttachToTheFinishedResultWithTheSameCallID(t *testing.T) {
	c := cases(t)[0]
	output := func(id string) string {
		return `{"timestamp":"2026-01-01T00:00:10Z","type":"response_item","payload":{"type":"function_call_output","call_id":"` + id + `","output":[{"type":"input_text","text":"shot"},{"type":"input_image","image_url":"data:image/jpeg;base64,/9j/4A=="}]}}`
	}
	for path, data := range c.Files {
		lines := strings.Split(data, "\n")
		for i, line := range lines {
			if strings.Contains(line, `"aggregated_output":"success a"`) {
				lines = append(lines[:i+1], append([]string{output("call-a"), output("call-pending"), output("call-absent")}, lines[i+1:]...)...)
				break
			}
		}
		c.Files[path] = strings.Join(lines, "\n")
	}
	snap := providertest.Parse(t, factory, c)
	d := snap.Sessions[0]
	var result *int
	for _, call := range d.ToolCalls {
		if call.NativeID != nil && *call.NativeID == "call-a" {
			result = call.ResultItemSeq
		}
	}
	var tool []model.Attachment
	for _, a := range d.Attachments {
		if a.TurnSeq == 0 {
			tool = append(tool, a)
		}
	}
	if result == nil || len(tool) != 1 || tool[0].ItemSeq != *result || tool[0].MediaType != "image/jpeg" || string(tool[0].Data) != "\xff\xd8\xff\xe0" {
		t.Fatalf("tool images %+v, result %v", tool, result)
	}
}

func TestImagesThatAreNotInlineAreUnsupportedAndInvalidInlineDataIsBad(t *testing.T) {
	for _, c := range []struct {
		replacement string
		want        model.DiagnosticCode
	}{
		{`"image_url":"https://example.com/a.png#`, model.DiagnosticUnsupportedAttachment},
		{`"image_url":"data:image/png;base64,!!!`, model.DiagnosticBadAttachment},
	} {
		files := map[string]string{}
		for rel, data := range cases(t)[0].Files {
			files[rel] = strings.Replace(data, `"image_url":"data:image/png;base64,`, c.replacement, 1)
		}
		snap := providertest.Parse(t, factory, providertest.FileCase{Name: "image", Files: files})
		var codes []model.DiagnosticCode
		for _, d := range snap.Diagnostics {
			if strings.HasPrefix(d.Key, "image:") {
				codes = append(codes, d.Code)
			}
		}
		if len(codes) != 1 || codes[0] != c.want {
			t.Errorf("%s: image diagnostics %v, want [%s]", c.replacement, codes, c.want)
		}
	}
}

func TestImageDiagnosticsNameTheirSource(t *testing.T) {
	c := externalImageCase(t)
	home := t.TempDir()
	var ref model.SourceRef
	for rel, data := range c.Files {
		path := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		ref = model.SourceRef{Agent: codex.Agent, Path: path}
	}
	res, err := codex.New(home).Parse(context.Background(), ref, nil, provider.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	var image bool
	for _, d := range res.Batch.Diagnostics {
		if d.Source != ref {
			t.Errorf("diagnostic %q has source %+v, want %+v", d.Key, d.Source, ref)
		}
		image = image || strings.HasPrefix(d.Key, "image:")
	}
	if !image {
		t.Fatalf("no image diagnostic in %+v", res.Batch.Diagnostics)
	}
}
