package filesource_test

import (
	"errors"

	"path/filepath"

	"strings"
	"testing"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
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
	linefile.Recording
}

const toyCwd = "/work"

type lines struct{}

func (lines) Start(ref model.SourceRef) (*state, error) {
	s := &state{linefile.Recording{Recorder: assemble.NewRecorder(key(ref))}}
	s.SetCwd(toyCwd)
	s.Settle()
	return s, nil
}

func (lines) Resume(*state) bool { return true }

func (lines) Decode(line []byte) (string, string, error) {
	text := strings.TrimSuffix(string(line), "\n")
	if strings.HasPrefix(text, "!") {
		return "", "", errors.New("bad line")
	}
	return text, "line", nil
}

func (lines) Translate(_ linefile.Location, s *state, text string) error {
	seq := s.Next(nil, "")
	s.Add(seq, model.ItemUserMessage, text, 0, nil)
	s.Finish(seq, model.TurnCompleted, nil)
	return nil
}

type titleState struct{ linefile.Recording }

type titleLines struct{}

func (titleLines) Start(model.SourceRef) (*titleState, error) {
	return &titleState{linefile.Recording{Recorder: assemble.NewRecorder(model.SessionKey{Agent: agent})}}, nil
}
func (titleLines) Resume(*titleState) bool { return true }
func (titleLines) Decode(line []byte) ([2]string, string, error) {
	id, title, ok := strings.Cut(strings.TrimSuffix(string(line), "\n"), "=")
	if !ok {
		return [2]string{}, "", errors.New("bad title")
	}
	return [2]string{id, title}, "title", nil
}
func (titleLines) Translate(_ linefile.Location, s *titleState, r [2]string) error {
	s.TitleOf(r[0], r[1])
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
