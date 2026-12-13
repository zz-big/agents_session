package filesource_test

import (
	"context"
	"errors"
	"fmt"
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
	}}
}

func (*toy) Info() provider.Info {
	return provider.Info{Agent: agent, DisplayName: "Toy", ParserVersion: 1}
}

func (t *toy) DescribeProject(_ context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	switch kind, _ := t.KindOf(ref); kind {
	case titles:
		return provider.SourceProject{Kind: provider.ProjectMetadata}, nil
	case sessions:
		return provider.SourceProject{Kind: provider.ProjectSession, Session: key(ref), Cwd: "/work"}, nil
	}
	return provider.SourceProject{}, fmt.Errorf("%w: not a toy source", provider.ErrProjectUnknown)
}

func (t *toy) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	return linefile.Parse(ctx, ref, cur, lim, nil, lines{})
}

func key(ref model.SourceRef) model.SessionKey {
	return model.SessionKey{Agent: agent, NativeID: strings.TrimSuffix(filepath.Base(ref.Path), ".log")}
}

type state struct {
	linefile.Checkpoint
	Turns int
}

type lines struct{}

func (lines) Start(model.SourceRef) (*state, error) {
	return &state{}, nil
}

func (lines) Resume(_ model.SourceRef, s *state) bool { return s.Turns >= 0 }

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
		b.Sessions = []model.Session{{Key: key(ref)}}
	}
}

var cases = []providertest.FileCase{
	{Name: "one session", Files: map[string]string{".toy/sessions/a.log": "hello\nworld\n"}},
	{Name: "nested sessions and a fixed file", Files: map[string]string{
		".toy/sessions/2026/a.log": "x\n!bad\ny\n",
		".toy/sessions/b.log":      "z\n",
		".toy/titles.log":          "t\n",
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

func TestDiscoverSkipsPrunedDirectoriesUnmatchedFilesAndSymlinks(t *testing.T) {
	home := t.TempDir()
	p := newToy(home)
	sessions := filepath.Join(home, ".toy", "sessions")
	write(t, filepath.Join(sessions, "keep.log"), "x\n")
	write(t, filepath.Join(sessions, "notes.txt"), "x\n")
	write(t, filepath.Join(sessions, "skipped", "hidden.log"), "x\n")
	if err := os.Symlink(filepath.Join(sessions, "keep.log"), filepath.Join(sessions, "link.log")); err != nil {
		t.Fatal(err)
	}
	refs, err := p.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []model.SourceRef{{Agent: agent, Path: filepath.Join(sessions, "keep.log")}}
	if !reflect.DeepEqual(refs, want) {
		t.Fatalf("Discover = %v, want %v", refs, want)
	}
}

func TestSourceForRejectsPathsOutsideRootsAndTheRootItself(t *testing.T) {
	home := t.TempDir()
	p := newToy(home)
	sessions := filepath.Join(home, ".toy", "sessions")
	for _, path := range []string{sessions, filepath.Join(home, ".toy", "other.log"), filepath.Join(sessions, "..", "escape.log")} {
		if ref, ok := p.SourceFor(path); ok {
			t.Errorf("SourceFor(%s) accepted %v", path, ref)
		}
	}
	if _, ok := p.SourceFor(filepath.Join(sessions, "x", "..", "a.log")); !ok {
		t.Error("SourceFor rejected an uncleaned path inside a root")
	}
	if _, ok := p.SourceFor(filepath.Join(home, ".toy", "titles.log")); !ok {
		t.Error("SourceFor rejected a fixed file")
	}
}

func TestClassifyGivesTheKindDiscoverAndSourceForAgreeOn(t *testing.T) {
	home := t.TempDir()
	p := newToy(home).(*toy)
	session := filepath.Join(home, ".toy", "sessions", "2026", "a.log")
	index := filepath.Join(home, ".toy", "titles.log")
	for path, want := range map[string]filesource.Kind{session: sessions, index: titles} {
		if got, ok := p.Classify(path); !ok || got != want {
			t.Errorf("Classify(%s) = %q, %v; want %q", path, got, ok, want)
		}
		ref, _ := p.SourceFor(path)
		if got, ok := p.KindOf(ref); !ok || got != want {
			t.Errorf("KindOf(%v) = %q, %v; want %q", ref, got, ok, want)
		}
	}
	for _, ref := range []model.SourceRef{
		{Agent: "other", Path: session},
		{Agent: agent, Path: filepath.Join(home, ".toy", "sessions") + "/x/../a.log"},
		{Agent: agent, Path: filepath.Join(home, ".toy", "notes.txt")},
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
