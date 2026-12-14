package service

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/store"
	"asx/internal/testkit"
)

func desktopFixture(t *testing.T) *Desktop {
	t.Helper()
	return desktopFixtureWithRoots(t, nil)
}

func desktopFixtureWithRoots(t *testing.T, roots []string) *Desktop {
	t.Helper()
	return desktopFixtureWith(t, roots, nil)
}

func desktopFixtureWith(t *testing.T, roots []string, references []model.Attachment) *Desktop {
	t.Helper()
	st := testkit.TempStore(t)
	key := model.SessionKey{Agent: "codex", NativeID: "session-a"}
	cwd, title, text, args := "/work/example", "Example", "find the prompt", "ls"
	ok := true
	started, active := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	model5, docName := "model-a", "reports/plan.pdf"
	batch := model.Batch{
		Sessions: []model.Session{{Key: key, Cwd: &cwd, StartedAt: &started, LastActiveAt: &active}},
		Titles:   []model.SessionTitle{{Session: key, Title: title}},
		Turns:    []model.Turn{{Session: key, Seq: 0, End: model.TurnCompleted, Model: &model5}},
		Items: []model.Item{
			{Session: key, TurnSeq: 0, Seq: 0, Kind: model.ItemUserMessage, Text: &text, Bytes: int64(len(text))},
			{Session: key, TurnSeq: 0, Seq: 1, Kind: model.ItemToolResult, Text: nil, Result: &model.Result{CallSeq: 2, OK: &ok}},
			{Session: key, TurnSeq: 0, Seq: 2, Kind: model.ItemToolCall, Text: &args, Bytes: 2, Call: &model.Call{Name: "shell", Args: &args}},
		},
		Attachments: []model.Attachment{
			{Session: key, TurnSeq: 0, ItemSeq: 0, Index: 0, Kind: model.AttachmentImage, MediaType: "image/png", Bytes: 3, Data: []byte("png")},
			{Session: key, TurnSeq: 0, ItemSeq: 0, Index: 1, Kind: model.AttachmentDocument, Name: &docName, MediaType: "application/pdf", Bytes: model.MaxAttachmentBytes + 1},
		},
	}
	for i, v := range references {
		v.Session, v.TurnSeq, v.ItemSeq, v.Index = key, 0, 0, 2+i
		batch.Attachments = append(batch.Attachments, v)
	}
	ref := model.SourceRef{Agent: "codex", Path: "/fake/session-a.jsonl"}
	if err := st.Apply(context.Background(), store.SourceState{Ref: ref}, batch); err != nil {
		t.Fatal(err)
	}
	scope, err := projects.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scope.Select(context.Background(), []string{"/work"}); err != nil {
		t.Fatal(err)
	}
	return NewDesktop(DesktopDeps{
		Scope:      scope,
		Agents:     []Agent{{Agent: "fake", DisplayName: "Fake Agent"}},
		AgentRoots: func(context.Context) ([]string, error) { return roots, nil },
		Machines:   NewMachines(t.TempDir(), Local(st, scope.Selected), nil),
		Shell:      &fakeShell{},
	})
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func wire(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDesktopWireNames(t *testing.T) {
	d := desktopFixture(t)
	ctx := context.Background()
	key := SessionKey{Agent: "codex", NativeID: "session-a"}

	summary, err := d.Session(ctx, "", key)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := wire(t, summary), `{"session":{"agent":"codex","nativeId":"session-a"},"title":"Example","cwd":"/work/example","project":"/work","branch":null,"startedAt":"2026-01-01T00:00:00Z","lastActiveAt":"2026-01-01T00:05:00Z","turns":1,"agentVersion":null,"models":["model-a"],"inputTokens":0,"outputTokens":0,"cacheRead":0}`; got != want {
		t.Fatalf("summary:\n%s\nwant:\n%s", got, want)
	}

	items, err := d.Items(ctx, "", ItemRequest{Session: key})
	if err != nil {
		t.Fatal(err)
	}
	got := wire(t, items)
	for _, want := range []string{
		`{"session":{"agent":"codex","nativeId":"session-a"},"turnSeq":0,"seq":0,"kind":"user_message","text":"find the prompt","call":null,"attachments":[{"session":{"agent":"codex","nativeId":"session-a"},"turnSeq":0,"itemSeq":0,"index":0,"kind":"image","name":null,"mediaType":"image/png","bytes":3,"stored":true,"path":null,"openable":false},{"session":{"agent":"codex","nativeId":"session-a"},"turnSeq":0,"itemSeq":0,"index":1,"kind":"document","name":"reports/plan.pdf","mediaType":"application/pdf","bytes":5242881,"stored":false,"path":null,"openable":false}]}`,
		`{"session":{"agent":"codex","nativeId":"session-a"},"turnSeq":0,"seq":1,"kind":"tool_result","text":null,"call":null,"attachments":[]}`,
		`{"session":{"agent":"codex","nativeId":"session-a"},"turnSeq":0,"seq":2,"kind":"tool_call","text":"ls","call":{"name":"shell","argSummary":"ls","resultItemSeq":1,"ok":true},"attachments":[]}`,
		`"next":""`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("items:\n%s\nmissing:\n%s", got, want)
		}
	}
	for _, internal := range []string{`"Session"`, `"NativeID"`, `"Bytes"`, `"At"`, `"Duration"`} {
		if strings.Contains(got, internal) {
			t.Fatalf("items leak %s:\n%s", internal, got)
		}
	}

	if got, want := wire(t, must(d.Projects(ctx, ""))), `{"selected":["/work"]}`; got != want {
		t.Fatalf("projects: %s, want %s", got, want)
	}

	hits, err := d.Search(ctx, "", SearchRequest{Text: "prompt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits.Hits) != 1 || !strings.Contains(wire(t, hits), `"title":"Example","project":"/work","at":"2026-01-01T00:05:00Z","field":"user_input","turnSeq":0,"itemSeq":0`) {
		t.Fatalf("search: %s", wire(t, hits))
	}
}

func TestDesktopEmptyPagesAreArrays(t *testing.T) {
	d := desktopFixture(t)
	ctx := context.Background()
	items, err := d.Items(ctx, "", ItemRequest{Session: SessionKey{Agent: "codex", NativeID: "session-a"}, Kinds: []model.ItemKind{model.ItemReasoning}})
	if err != nil {
		t.Fatal(err)
	}
	if got := wire(t, items); got != `{"items":[],"next":""}` {
		t.Fatalf("items: %s", got)
	}
	hits, err := d.Search(ctx, "", SearchRequest{Text: "absent"})
	if err != nil {
		t.Fatal(err)
	}
	if got := wire(t, hits); got != `{"hits":[],"next":""}` {
		t.Fatalf("search: %s", got)
	}
}

func TestDesktopSessionsPageOneSelectedProject(t *testing.T) {
	d := desktopFixture(t)
	ctx := context.Background()
	page, err := d.Sessions(ctx, "", SessionsRequest{Project: "/work"})
	if err != nil || len(page.Sessions) != 1 || page.Sessions[0].Project != "/work" || page.Sessions[0].Turns != 1 {
		t.Fatalf("project page: %+v %v", page, err)
	}
	if _, err := d.Sessions(ctx, "", SessionsRequest{Project: "/work/example"}); err == nil {
		t.Fatal("unselected project listed")
	}
}

func TestDesktopAttachmentContentAndNames(t *testing.T) {
	d := desktopFixture(t)
	ctx := context.Background()
	key := AttachmentKey{Session: SessionKey{Agent: "codex", NativeID: "session-a"}}
	content, err := d.Attachment(ctx, "", key)
	if err != nil || string(content.Data) != "png" || content.FileName != "image-1-0-1.png" || content.MediaType != "image/png" {
		t.Fatalf("image: %+v %v", content, err)
	}
	if got := wire(t, content); got != `{"fileName":"image-1-0-1.png","mediaType":"image/png","data":"cG5n"}` {
		t.Fatalf("wire: %s", got)
	}
	key.Index = 1
	if _, err := d.Attachment(ctx, "", key); !errors.Is(err, ErrAttachmentNotStored) {
		t.Fatalf("oversized document: %v", err)
	}
	key.Index = 7
	if _, err := d.Attachment(ctx, "", key); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestDesktopSaveAttachmentRefusesAgentDataAndWritesElsewhere(t *testing.T) {
	agent, out := t.TempDir(), t.TempDir()
	d := desktopFixtureWithRoots(t, []string{agent})
	ctx := context.Background()
	key := AttachmentKey{Session: SessionKey{Agent: "codex", NativeID: "session-a"}}
	save := func(path string, chooseErr error) (bool, error) {
		d.shell = &fakeShell{choose: func(fileName string) (string, error) {
			if fileName != "image-1-0-1.png" {
				t.Fatalf("suggested %q", fileName)
			}
			return path, chooseErr
		}}
		return d.SaveAttachment(ctx, "", key)
	}
	for _, path := range []string{filepath.Join(agent, "sub", "copy.png"), filepath.Join(agent, "copy.png")} {
		if saved, err := save(path, nil); saved || !errors.Is(err, ErrInsideAgentData) {
			t.Fatalf("inside agent data %s: %v %v", path, saved, err)
		}
	}
	if entries, _ := os.ReadDir(agent); len(entries) != 0 {
		t.Fatalf("wrote into agent data: %v", entries)
	}
	if saved, err := save("relative.png", nil); saved || err == nil {
		t.Fatal("relative path accepted")
	}
	if saved, err := save("", nil); saved || err != nil {
		t.Fatalf("cancelled dialog: %v %v", saved, err)
	}
	dialogErr := errors.New("dialog failed")
	if saved, err := save("", dialogErr); saved || !errors.Is(err, dialogErr) {
		t.Fatalf("dialog error: %v %v", saved, err)
	}
	if saved, err := save(filepath.Join(out, "missing", "copy.png"), nil); saved || err == nil {
		t.Fatalf("write failure reported as saved: %v %v", saved, err)
	}
	target := filepath.Join(out, "copy.png")
	if saved, err := save(target, nil); !saved || err != nil {
		t.Fatal(saved, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "png" {
		t.Fatalf("saved %q %v", data, err)
	}
}

func TestDesktopRevealsAndOpensOnlyExistingReferencedFiles(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	doc, script, app, gone := write("plan.docx"), write("run.command"), filepath.Join(dir, "Tool.app"), filepath.Join(dir, "gone.pdf")
	if err := os.Mkdir(app, 0o700); err != nil {
		t.Fatal(err)
	}
	var refs []model.Attachment
	for _, path := range []string{doc, script, app, gone, "relative.pdf"} {
		refs = append(refs, model.Attachment{Kind: model.AttachmentFile, MediaType: "application/octet-stream", Path: &path})
	}
	d := desktopFixtureWith(t, nil, refs)
	ctx := context.Background()
	key := func(index int) AttachmentKey {
		return AttachmentKey{Session: SessionKey{Agent: "codex", NativeID: "session-a"}, Index: index}
	}
	shell := &fakeShell{}
	d.shell = shell
	if err := d.OpenAttachment(ctx, key(2)); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{3, 4} {
		if err := d.OpenAttachment(ctx, key(i)); !errors.Is(err, ErrAttachmentNotOpenable) {
			t.Errorf("attachment %d opened: %v", i, err)
		}
		if err := d.RevealAttachment(ctx, key(i)); err != nil {
			t.Errorf("attachment %d not revealed: %v", i, err)
		}
	}
	if err := d.RevealAttachment(ctx, key(5)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
	for _, i := range []int{0, 6} {
		if err := d.RevealAttachment(ctx, key(i)); !errors.Is(err, ErrAttachmentWithoutPath) {
			t.Errorf("attachment %d without an absolute path: %v", i, err)
		}
	}
	if want := []string{doc, script, app}; !slices.Equal(shell.acted, want) {
		t.Errorf("acted on %v, want %v", shell.acted, want)
	}
	page, err := d.Items(ctx, "", ItemRequest{Session: SessionKey{Agent: "codex", NativeID: "session-a"}})
	if err != nil {
		t.Fatal(err)
	}
	attached := page.Items[0].Attachments
	if a := attached[2]; a.Path == nil || *a.Path != doc || a.Stored || !a.Openable {
		t.Errorf("page reference %+v", a)
	}
	if a := attached[3]; a.Openable {
		t.Errorf("a script is listed as openable: %+v", a)
	}
}

func TestDesktopOpensTheTargetOfALinkOnlyWhenTheTargetIsOpenable(t *testing.T) {
	dir := t.TempDir()
	script, real := filepath.Join(dir, "run.command"), filepath.Join(dir, "real.pdf")
	disguised, linked := filepath.Join(dir, "plan.pdf"), filepath.Join(dir, "notes.pdf")
	for _, path := range []string{script, real} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(script, disguised); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, linked); err != nil {
		t.Fatal(err)
	}
	var refs []model.Attachment
	for _, path := range []string{disguised, linked} {
		refs = append(refs, model.Attachment{Kind: model.AttachmentDocument, MediaType: "application/pdf", Path: &path})
	}
	d := desktopFixtureWith(t, nil, refs)
	key := func(index int) AttachmentKey {
		return AttachmentKey{Session: SessionKey{Agent: "codex", NativeID: "session-a"}, Index: index}
	}
	shell := &fakeShell{}
	d.shell = shell
	if err := d.OpenAttachment(context.Background(), key(2)); !errors.Is(err, ErrAttachmentNotOpenable) {
		t.Errorf("a pdf link to a script was opened: %v", err)
	}
	if err := d.OpenAttachment(context.Background(), key(3)); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{resolved}; !slices.Equal(shell.acted, want) {
		t.Errorf("opened %v, want %v", shell.acted, want)
	}
}

func TestDesktopListsAgentsWithDisplayNamesAsACopy(t *testing.T) {
	d := desktopFixture(t)
	got := d.Agents()
	if len(got) != 1 || got[0].Agent != "fake" || got[0].DisplayName != "Fake Agent" {
		t.Fatalf("agents %+v", got)
	}
	got[0].DisplayName = "changed"
	if d.Agents()[0].DisplayName != "Fake Agent" {
		t.Fatal("Agents exposed internal state")
	}
}

func TestDesktopOutlineGivesTheFirstPromptOfEachTurnCollapsedAndCut(t *testing.T) {
	st := testkit.TempStore(t)
	key := model.SessionKey{Agent: "codex", NativeID: "session-o"}
	first, queued, long, spaced := "first\n  prompt ", "queued in the same turn", strings.Repeat("x", 200), "  a  b  "+strings.Repeat("y", 100)
	items := []model.Item{
		{Session: key, TurnSeq: 0, Seq: 0, Kind: model.ItemUserMessage, Text: &first},
		{Session: key, TurnSeq: 0, Seq: 1, Kind: model.ItemAssistantMessage, Text: &queued},
		{Session: key, TurnSeq: 0, Seq: 3, Kind: model.ItemUserMessage, Text: &queued},
		{Session: key, TurnSeq: 1, Seq: 0, Kind: model.ItemUserMessage, Text: &long},
		{Session: key, TurnSeq: 2, Seq: 0, Kind: model.ItemUserMessage, Text: new("")},
		{Session: key, TurnSeq: 3, Seq: 0, Kind: model.ItemUserMessage, Text: &spaced},
	}
	for i := 4; i < store.MaxPageSize+6; i++ {
		text := "turn"
		items = append(items, model.Item{Session: key, TurnSeq: i, Seq: 0, Kind: model.ItemUserMessage, Text: &text})
	}
	if err := st.Apply(context.Background(), store.SourceState{Ref: model.SourceRef{Agent: "codex", Path: "/fake/o.jsonl"}}, model.Batch{
		Sessions: []model.Session{{Key: key}}, Items: items,
	}); err != nil {
		t.Fatal(err)
	}
	d := NewDesktop(DesktopDeps{Machines: NewMachines(t.TempDir(), Local(st, nil), nil)})
	got, err := d.Outline(context.Background(), "", SessionKey{Agent: "codex", NativeID: "session-o"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != store.MaxPageSize+6 || got[len(got)-1].TurnSeq != store.MaxPageSize+5 {
		t.Fatalf("outline spans %d turns, last %+v", len(got), got[len(got)-1])
	}
	want := []OutlineTurn{{0, "first prompt"}, {1, strings.Repeat("x", OutlinePromptRunes)}, {2, ""}, {3, "a b " + strings.Repeat("y", OutlinePromptRunes-4)}}
	if !reflect.DeepEqual(got[:4], want) {
		t.Fatalf("outline head:\n%+v\nwant:\n%+v", got[:4], want)
	}
	if got, want := wire(t, got[0]), `{"turnSeq":0,"prompt":"first prompt"}`; got != want {
		t.Fatalf("wire %s, want %s", got, want)
	}
}

func TestDesktopItemsReadBackwardBeforeATurn(t *testing.T) {
	d := desktopFixture(t)
	key := SessionKey{Agent: "codex", NativeID: "session-a"}
	before := 1
	page, err := d.Items(context.Background(), "", ItemRequest{Session: key, BeforeTurn: &before, Backward: true, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].TurnSeq != 0 || page.Items[0].Seq != 2 || page.Next == "" {
		t.Fatalf("first backward page %+v", page)
	}
	page, err = d.Items(context.Background(), "", ItemRequest{Session: key, BeforeTurn: &before, Backward: true, Limit: 1, Cursor: page.Next})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Seq != 1 {
		t.Fatalf("second backward page %+v", page)
	}
}

type fakeShell struct {
	choose func(name string) (string, error)
	acted  []string
}

func (s *fakeShell) ChooseFolder() (string, error)              { return "", nil }
func (s *fakeShell) ChooseSaveFile(name string) (string, error) { return s.choose(name) }
func (s *fakeShell) Reveal(path string) error                   { s.acted = append(s.acted, path); return nil }
func (s *fakeShell) Open(path string) error                     { s.acted = append(s.acted, path); return nil }
func (s *fakeShell) OpenURL(url string) error                   { s.acted = append(s.acted, url); return nil }

func TestDesktopRefusesDialogsAndOpeningWithoutAWindow(t *testing.T) {
	d := desktopFixture(t)
	d.shell = nil
	key := AttachmentKey{Session: SessionKey{Agent: "codex", NativeID: "session-a"}}
	if _, err := d.ChooseFolder(); !errors.Is(err, ErrNoShell) {
		t.Fatalf("choose folder: %v", err)
	}
	if _, err := d.SaveAttachment(context.Background(), "", key); !errors.Is(err, ErrNoShell) || !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("save: %v", err)
	}
	if err := d.RevealAttachment(context.Background(), key); !errors.Is(err, ErrNoShell) {
		t.Fatalf("reveal: %v", err)
	}
}
