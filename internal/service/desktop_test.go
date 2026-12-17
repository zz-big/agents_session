package service

import (
	"context"

	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"slices"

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
		Command:    "asx",
	})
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

type fakeShell struct {
	choose   func(name string) (string, error)
	acted    []string
	quits    int
	trashErr error
}

func (s *fakeShell) ChooseFolder() (string, error)              { return "", nil }
func (s *fakeShell) ChooseSaveFile(name string) (string, error) { return s.choose(name) }
func (s *fakeShell) Reveal(path string) error                   { s.acted = append(s.acted, path); return nil }
func (s *fakeShell) Open(path string) error                     { s.acted = append(s.acted, path); return nil }
func (s *fakeShell) MoveToTrash(path string) error {
	if s.trashErr == nil {
		s.acted = append(s.acted, path)
	}
	return s.trashErr
}
func (s *fakeShell) Quit()                    { s.quits++ }
func (s *fakeShell) OpenURL(url string) error { s.acted = append(s.acted, url); return nil }
