package filesource_test

import (
	"context"
	"errors"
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
		Sources: map[filesource.Kind]filesource.Source{
			sessions: {Parser: linefile.NewSource(lines{}, linefile.Options{Catalog: lineCatalog})},
			titles:   {Mode: provider.Annotation, Parser: linefile.NewSource(titleLines{}, linefile.Options{})},
		},
	}}
}

var lineCatalog = linefile.Catalog{
	Kind:  func(line []byte) (string, bool) { return "line", len(line) > 0 },
	Roles: map[string]linefile.Role{"line": linefile.Handled},
}

func (*toy) Info() provider.Info {
	return provider.Info{Agent: agent, DisplayName: "Toy", ParserVersion: 1}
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

func (lines) Resume(s *state) bool { return s.Turns >= 0 }

func (lines) Identity(s *state) (model.Session, bool) {
	cwd := toyCwd
	return model.Session{Key: s.Key, Cwd: &cwd}, true
}

func (lines) Line(at linefile.Location, s *state, line []byte, b *model.Batch) error {
	text := strings.TrimSuffix(string(line), "\n")
	if strings.HasPrefix(text, "!") {
		return errors.New("bad line")
	}
	b.Turns = append(b.Turns, model.Turn{Session: key(at.Ref), Seq: s.Turns, End: model.TurnCompleted})
	b.Items = append(b.Items, model.Item{Session: key(at.Ref), TurnSeq: s.Turns, Kind: model.ItemUserMessage, Text: &text, Bytes: int64(len(text))})
	s.Turns++
	cwd := toyCwd
	b.Sessions = []model.Session{{Key: key(at.Ref), Cwd: &cwd}}
	return nil
}

type titleState struct{ linefile.Checkpoint }

type titleLines struct{}

func (titleLines) Start(model.SourceRef) (*titleState, error) { return &titleState{}, nil }
func (titleLines) Resume(*titleState) bool                    { return true }
func (titleLines) Identity(*titleState) (model.Session, bool) { return model.Session{}, false }
func (titleLines) Line(_ linefile.Location, _ *titleState, line []byte, b *model.Batch) error {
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

func TestKindOfGivesTheKindInventoryAndRouteAgreeOn(t *testing.T) {
	home := t.TempDir()
	p := newToy(home).(*toy)
	session := filepath.Join(home, ".toy", "sessions", "2026", "a.log")
	index := filepath.Join(home, ".toy", "titles.log")
	for path, want := range map[string]filesource.Kind{session: sessions, index: titles} {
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

func TestLayoutParseRejectsRefsWithoutASource(t *testing.T) {
	home := t.TempDir()
	p := newToy(home)
	for _, ref := range []model.SourceRef{
		{Agent: agent, Path: filepath.Join(home, ".toy", "other.txt")},
		{Agent: "other", Path: filepath.Join(home, ".toy", "sessions", "a.log")},
	} {
		if _, err := p.Parse(context.Background(), ref, nil, provider.Limits{}); !errors.Is(err, provider.ErrBroken) {
			t.Errorf("parse %+v: %v", ref, err)
		}
	}
}

func TestLayoutIdentifyLeavesAnnotationAndUnknownRefsWithoutAProject(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, ".toy", "titles.log"), "a=Greeting\n")
	p := newToy(home)
	for _, path := range []string{filepath.Join(home, ".toy", "titles.log"), filepath.Join(home, ".toy", "other.txt")} {
		if _, err := p.Identify(context.Background(), model.SourceRef{Agent: agent, Path: path}); !errors.Is(err, provider.ErrProjectUnknown) {
			t.Errorf("identify %s: %v", path, err)
		}
	}
}

func TestLayoutCatalogsComeFromCatalogedSources(t *testing.T) {
	home := t.TempDir()
	l := filesource.Layout{
		Agent: agent,
		Roots: []string{home},
		Match: func(_, rel string) (filesource.Kind, bool) { return filesource.Kind(filepath.Ext(rel)), true },
		Sources: map[filesource.Kind]filesource.Source{
			".a": {Parser: linefile.NewSource(lines{}, linefile.Options{Catalog: lineCatalog})},
			".c": {Parser: linefile.NewSource(titleLines{}, linefile.Options{})},
		},
	}
	if got := l.Catalogs(); len(got) != 1 {
		t.Fatalf("catalogs %d", len(got))
	}
	if _, _, ok := l.CatalogFor(model.SourceRef{Agent: agent, Path: filepath.Join(home, "x.a")}); !ok {
		t.Error("catalogued source has no catalog")
	}
	if _, _, ok := l.CatalogFor(model.SourceRef{Agent: agent, Path: filepath.Join(home, "x.c")}); ok {
		t.Error("uncatalogued source has a catalog")
	}
}

func TestWholeFileSourcesHaveNoProjectOrCatalog(t *testing.T) {
	w := filesource.WholeFile(func(context.Context, model.SourceRef) (provider.ParseResult, error) {
		return provider.ParseResult{Batch: model.Batch{Titles: []model.SessionTitle{{Title: "t"}}}}, nil
	})
	got, err := w.Parse(context.Background(), model.SourceRef{}, model.Cursor("ignored"), provider.Limits{MaxBytes: 1})
	if err != nil || len(got.Batch.Titles) != 1 {
		t.Errorf("parse %+v %v", got, err)
	}
	if _, err := w.Identify(context.Background(), model.SourceRef{}); !errors.Is(err, provider.ErrProjectUnknown) {
		t.Errorf("identify %v", err)
	}
	if _, _, ok := w.Catalog(); ok {
		t.Error("whole source has a catalog")
	}
}

func TestLayoutTreatsAMatchedKindWithoutASourceAsNoSource(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, "x.a"), "line\n")
	write(t, filepath.Join(home, "x.b"), "line\n")
	l := filesource.Layout{
		Agent:   agent,
		Watch:   home,
		Roots:   []string{home},
		Match:   func(_, rel string) (filesource.Kind, bool) { return filesource.Kind(filepath.Ext(rel)), true },
		Sources: map[filesource.Kind]filesource.Source{".a": {Parser: linefile.NewSource(lines{}, linefile.Options{})}},
	}
	inv, err := l.Inventory(context.Background())
	if err != nil || len(inv.Units) != 1 || filepath.Base(inv.Units[0].Ref.Path) != "x.a" {
		t.Fatalf("inventory %+v %v", inv, err)
	}
	if r := l.Route(filepath.Join(home, "x.b")); len(r.Refs) != 0 {
		t.Errorf("route %+v", r)
	}
}

func TestWholeFileDiagnosticsNameTheParsedSource(t *testing.T) {
	ref := model.SourceRef{Agent: agent, Path: "/fake/state.json"}
	w := filesource.WholeFile(func(context.Context, model.SourceRef) (provider.ParseResult, error) {
		return provider.ParseResult{Batch: model.Batch{Diagnostics: []model.Diagnostic{{Key: "k", Code: model.DiagnosticBadRecord}}}}, nil
	})
	res, err := w.Parse(context.Background(), ref, nil, provider.Limits{})
	if err != nil || len(res.Batch.Diagnostics) != 1 || res.Batch.Diagnostics[0].Source != ref {
		t.Fatalf("diagnostics %+v %v", res.Batch.Diagnostics, err)
	}
}

func TestUnderRejectsTheRootItselfAndPathsThatEscapeIt(t *testing.T) {
	if rel, ok := filesource.Under("/root", "/root/a/../b"); !ok || rel != "b" {
		t.Errorf("inside: %q %v", rel, ok)
	}
	for _, path := range []string{"/root", "/root/..", "/rooted/a", "/other/a", "relative"} {
		if rel, ok := filesource.Under("/root", path); ok {
			t.Errorf("Under(/root, %q) = %q", path, rel)
		}
	}
}
