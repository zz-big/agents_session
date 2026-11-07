package codex_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"asx/internal/memstore"
	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/codex"
	"asx/internal/provider/providertest"
	"asx/internal/store/storetest"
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
func TestFileContract(t *testing.T)         { providertest.RunFile(t, factory, cases(t)) }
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
func drain(t *testing.T, p provider.Provider, ref model.SourceRef, s *memstore.Store) {
	t.Helper()
	var cur model.Cursor
	for {
		r, err := p.Parse(context.Background(), ref, cur, provider.Limits{MaxBytes: 1})
		if err != nil || r.Reset {
			t.Fatalf("parse: %v reset=%v", err, r.Reset)
		}
		state, _, stateErr := s.SourceState(context.Background(), ref)
		if stateErr != nil {
			t.Fatal(stateErr)
		}
		state.Ref = ref
		state.Cursor = r.Next
		if err = s.Apply(context.Background(), state, r.Batch); err != nil {
			t.Fatal(err)
		}
		cur = r.Next
		if !r.More {
			return
		}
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
			s := memstore.New()
			ref, _ := p.SourceFor(plain)
			drain(t, p, ref, s)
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
			ref, _ = p.SourceFor(compressed)
			other := memstore.New()
			drain(t, p, ref, other)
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
			drain(t, p, ref, s)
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
func FuzzCursor(f *testing.F) { providertest.FuzzCursor(f, factory, cases(f)[0]) }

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
