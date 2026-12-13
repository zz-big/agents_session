package filesource_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
	"asx/internal/provider/providertest"
)

const agent model.Agent = "toy"

const (
	sessions filesource.Kind = "sessions"
	titles   filesource.Kind = "titles"
)

type toy struct {
	filesource.Layout
	root string
}

func newToy(home string) provider.Provider {
	root := filepath.Join(home, ".toy")
	return &toy{root: root, Layout: filesource.Layout{
		Agent:   agent,
		DataDir: root,
		Watch:   root,
		Roots:   []string{filepath.Join(root, "sessions")},
		Files:   []filesource.File{{Path: filepath.Join(root, "titles.log"), Kind: titles}},
		Descend: func(_, rel string) bool { return !strings.HasPrefix(filepath.Base(rel), "skip") },
		Match:   func(_, rel string) (filesource.Kind, bool) { return sessions, strings.HasSuffix(rel, ".log") },
		Mode:    modeOf,
	}}
}

func modeOf(kind filesource.Kind) provider.Mode {
	if kind == titles {
		return provider.Annotation
	}
	return provider.Incremental
}

func (*toy) Info() provider.Info {
	return provider.Info{Agent: agent, DisplayName: "Toy", ParserVersion: 1}
}

func (t *toy) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if kind, _ := t.KindOf(ref); kind != sessions {
		return provider.SourceProject{}, fmt.Errorf("%w: not a toy session", provider.ErrProjectUnknown)
	}
	return linefile.Identify(ctx, ref, nil, lines{})
}

func (t *toy) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	switch kind, _ := t.KindOf(ref); kind {
	case sessions:
		return linefile.Parse(ctx, ref, cur, lim, nil, lines{})
	case titles:
		return linefile.Parse(ctx, ref, cur, lim, nil, titleLines{})
	}
	return provider.ParseResult{}, fmt.Errorf("not a toy source: %w", provider.ErrBroken)
}

func key(ref model.SourceRef) model.SessionKey {
	return model.SessionKey{Agent: agent, NativeID: strings.TrimSuffix(filepath.Base(ref.Path), ".log")}
}

type state struct {
	linefile.Checkpoint
	Turns int
	Key   model.SessionKey
}

const toyCwd = "/work"

type lines struct{}

func (lines) Start(ref model.SourceRef) (*state, error) {
	return &state{Key: key(ref)}, nil
}

func (lines) Resume(ref model.SourceRef, s *state) bool { return s.Turns >= 0 && s.Key == key(ref) }

func (lines) Identity(s *state) (model.Session, bool) {
	cwd := toyCwd
	return model.Session{Key: s.Key, Cwd: &cwd}, true
}

func (lines) Line(ref model.SourceRef, s *state, _ int64, line []byte, b *model.Batch) error {
	text := strings.TrimSuffix(string(line), "\n")
	if strings.HasPrefix(text, "!") {
		return errors.New("bad line")
	}
	b.Turns = append(b.Turns, model.Turn{Session: key(ref), Seq: s.Turns, End: model.TurnCompleted})
	b.Items = append(b.Items, model.Item{Session: key(ref), TurnSeq: s.Turns, Kind: model.ItemUserMessage, Text: &text, Bytes: int64(len(text))})
	s.Turns++
	return nil
}

func (lines) Finish(ref model.SourceRef, _ *state, b *model.Batch) {
	if len(b.Turns) > 0 {
		cwd := toyCwd
		b.Sessions = []model.Session{{Key: key(ref), Cwd: &cwd}}
	}
}

type titleState struct{ linefile.Checkpoint }

type titleLines struct{}

func (titleLines) Start(model.SourceRef) (*titleState, error) { return &titleState{}, nil }
func (titleLines) Resume(model.SourceRef, *titleState) bool   { return true }
func (titleLines) Identity(*titleState) (model.Session, bool) { return model.Session{}, false }
func (titleLines) Line(_ model.SourceRef, _ *titleState, _ int64, line []byte, b *model.Batch) error {
	id, title, ok := strings.Cut(strings.TrimSuffix(string(line), "\n"), "=")
	if !ok {
		return errors.New("bad title")
	}
	b.Titles = append(b.Titles, model.SessionTitle{Session: model.SessionKey{Agent: agent, NativeID: id}, Title: title})
	return nil
}

var cases = []providertest.FileCase{
	{Name: "one session", Files: map[string]string{".toy/sessions/a.log": "hello\nworld\n"}},
	{Name: "nested sessions and a fixed file", Files: map[string]string{
		".toy/sessions/2026/a.log": "x\n!bad\ny\n",
		".toy/sessions/b.log":      "z\n",
		".toy/titles.log":          "a=Greeting\nnot a title\n",
	}},
}

func TestLayoutWithLineDriverMeetsContract(t *testing.T) {
	providertest.RunFile(t, newToy, cases)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInventorySkipsPrunedDirectoriesUnmatchedFilesAndSymlinks(t *testing.T) {
	home := t.TempDir()
	p := newToy(home)
	sessions := filepath.Join(home, ".toy", "sessions")
	write(t, filepath.Join(sessions, "keep.log"), "x\n")
	write(t, filepath.Join(sessions, "notes.txt"), "x\n")
	write(t, filepath.Join(sessions, "skipped", "hidden.log"), "x\n")
	if err := os.Symlink(filepath.Join(sessions, "keep.log"), filepath.Join(sessions, "link.log")); err != nil {
		t.Fatal(err)
	}
	inv, err := p.Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var refs []model.SourceRef
	for _, u := range inv.Units {
		refs = append(refs, u.Ref)
	}
	want := []model.SourceRef{{Agent: agent, Path: filepath.Join(sessions, "keep.log")}}
	if !reflect.DeepEqual(refs, want) || !reflect.DeepEqual(inv.Watch, []string{filepath.Join(home, ".toy")}) {
		t.Fatalf("Inventory = %+v, want units %v", inv, want)
	}
}

func TestInventoryIsEmptyWhenNotInstalled(t *testing.T) {
	inv, err := newToy(t.TempDir()).Inventory(context.Background())
	if err != nil || len(inv.Units) != 0 || len(inv.Watch) != 0 {
		t.Fatalf("Inventory = %+v, %v", inv, err)
	}
}

func TestStatGivesModeAndAFingerprintThatChangesWithTheFile(t *testing.T) {
	home := t.TempDir()
	p := newToy(home)
	index := filepath.Join(home, ".toy", "titles.log")
	write(t, index, "a=x\n")
	ref := model.SourceRef{Agent: agent, Path: index}
	before, err := p.Stat(context.Background(), ref)
	if err != nil || before.Mode != provider.Annotation || before.Fingerprint == "" {
		t.Fatalf("Stat = %+v, %v", before, err)
	}
	write(t, index, "a=x\nb=y\n")
	after, _ := p.Stat(context.Background(), ref)
	if after.Fingerprint == before.Fingerprint {
		t.Fatal("fingerprint did not change with the file")
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Stat(context.Background(), ref); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Stat on a removed file: %v", err)
	}
	if _, err := p.Stat(context.Background(), model.SourceRef{Agent: agent, Path: index, Unit: "u"}); !errors.Is(err, provider.ErrBroken) {
		t.Fatalf("Stat on a foreign ref: %v", err)
	}
}

func TestRouteRejectsPathsOutsideRootsAndTheRootItself(t *testing.T) {
	home := t.TempDir()
	p := newToy(home)
	sessions := filepath.Join(home, ".toy", "sessions")
	for _, path := range []string{sessions, filepath.Join(home, ".toy", "other.log"), filepath.Join(sessions, "..", "escape.log")} {
		if r := p.Route(path); len(r.Refs) != 0 || r.Rescan {
			t.Errorf("Route(%s) = %+v", path, r)
		}
	}
	if r := p.Route(filepath.Join(sessions, "x", "..", "a.log")); len(r.Refs) != 1 || r.Refs[0].Path != filepath.Join(sessions, "a.log") {
		t.Errorf("Route of an uncleaned path inside a root = %+v", r)
	}
	if r := p.Route(filepath.Join(home, ".toy", "titles.log")); len(r.Refs) != 1 {
		t.Error("Route rejected a fixed file")
	}
}

func TestClassifyGivesTheKindInventoryAndRouteAgreeOn(t *testing.T) {
	home := t.TempDir()
	p := newToy(home).(*toy)
	session := filepath.Join(home, ".toy", "sessions", "2026", "a.log")
	index := filepath.Join(home, ".toy", "titles.log")
	for path, want := range map[string]filesource.Kind{session: sessions, index: titles} {
		if got, ok := p.Classify(path); !ok || got != want {
			t.Errorf("Classify(%s) = %q, %v; want %q", path, got, ok, want)
		}
		ref := p.Route(path).Refs[0]
		if got, ok := p.KindOf(ref); !ok || got != want {
			t.Errorf("KindOf(%v) = %q, %v; want %q", ref, got, ok, want)
		}
	}
	for _, ref := range []model.SourceRef{
		{Agent: "other", Path: session},
		{Agent: agent, Path: filepath.Join(home, ".toy", "sessions") + "/x/../a.log"},
		{Agent: agent, Path: filepath.Join(home, ".toy", "notes.txt")},
		{Agent: agent, Path: session, Unit: "u"},
	} {
		if kind, ok := p.KindOf(ref); ok {
			t.Errorf("KindOf(%v) accepted %q", ref, kind)
		}
	}
}

func TestDetectReadsVersionOnlyWhenInstalled(t *testing.T) {
	home := t.TempDir()
	calls := 0
	version := "1.2.3"
	l := filesource.Layout{
		Agent: agent, DataDir: filepath.Join(home, ".toy"), Watch: filepath.Join(home, ".toy"),
		Roots: []string{filepath.Join(home, ".toy", "sessions")},
		Match: func(_, rel string) (filesource.Kind, bool) { return sessions, true },
		Version: func(context.Context, []model.SourceRef) (*string, error) {
			calls++
			return &version, nil
		},
	}
	d, err := l.Detect(context.Background())
	if err != nil || d.Installed || d.Version != nil || calls != 0 {
		t.Fatalf("missing install: %+v, %v, %d version calls", d, err, calls)
	}
	write(t, filepath.Join(home, ".toy", "sessions", "a.log"), "x\n")
	d, err = l.Detect(context.Background())
	if err != nil || !d.Installed || d.Version == nil || *d.Version != version || d.DataDir != l.DataDir {
		t.Fatalf("installed: %+v, %v", d, err)
	}
}

func TestDetectReportsVersionErrors(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, ".toy", "a.log"), "x\n")
	broken := errors.New("unreadable")
	l := filesource.Layout{
		Agent: agent, Watch: filepath.Join(home, ".toy"), Roots: []string{filepath.Join(home, ".toy")},
		Match:   func(_, rel string) (filesource.Kind, bool) { return sessions, true },
		Version: func(context.Context, []model.SourceRef) (*string, error) { return nil, broken },
	}
	if _, err := l.Detect(context.Background()); !errors.Is(err, broken) {
		t.Fatalf("Detect error = %v, want %v", err, broken)
	}
}
