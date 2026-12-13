package kimi

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
)

const Agent model.Agent = "kimi"

const (
	wireSource  filesource.Kind = "wire"
	stateSource filesource.Kind = "state"
)

const titleRunPrefix = "ctitle-"

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	filesource.Layout
	sessions string
}

func New(home string) *Provider {
	dataDir := filepath.Join(home, "Library", "Application Support", "kimi-desktop", "daimon-share", "daimon", "runtime", "kimi-code", "home")
	p := &Provider{sessions: filepath.Join(dataDir, "sessions")}
	p.Layout = filesource.Layout{
		Agent:   Agent,
		DataDir: dataDir,
		Watch:   p.sessions,
		Roots:   []string{p.sessions},
		Descend: func(_, rel string) bool { return descend(rel) },
		Match:   func(_, rel string) (filesource.Kind, bool) { s, ok := sourceFrom(rel); return s.kind, ok },
		Mode:    modeOf,
	}
	p.Sources = map[filesource.Kind]linefile.Source{
		wireSource:  linefile.Bind(transcripts{p}, linefile.Options{Catalog: &Catalog}),
		stateSource: filesource.Whole(p.parseState),
	}
	return p
}

func (*Provider) Info() provider.Info {
	return provider.Info{Agent: Agent, DisplayName: "Kimi", ParserVersion: 2, Coverage: coverage}
}

func modeOf(kind filesource.Kind) provider.Mode {
	if kind == wireSource {
		return provider.Incremental
	}
	return provider.Annotation
}

func descend(rel string) bool {
	parts := strings.Split(rel, string(filepath.Separator))
	switch len(parts) {
	case 1:
		return true
	case 2:
		return !strings.HasPrefix(parts[1], titleRunPrefix)
	case 3:
		return parts[2] == "agents"
	case 4:
		return parts[3] == "main"
	}
	return false
}

type sessionPath struct {
	kind filesource.Kind
	id   string
	dir  string
}

func sourceFrom(rel string) (sessionPath, bool) {
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) < 3 || parts[0] == "" || parts[1] == "" || strings.HasPrefix(parts[1], titleRunPrefix) {
		return sessionPath{}, false
	}
	s := sessionPath{id: parts[1], dir: filepath.Join(parts[0], parts[1])}
	switch {
	case len(parts) == 3 && parts[2] == "state.json":
		s.kind = stateSource
	case len(parts) == 5 && parts[2] == "agents" && parts[3] == "main" && parts[4] == "wire.jsonl":
		s.kind = wireSource
	default:
		return sessionPath{}, false
	}
	return s, true
}

func (p *Provider) source(ref model.SourceRef) (sessionPath, bool) {
	if _, ok := p.KindOf(ref); !ok {
		return sessionPath{}, false
	}
	rel, err := filepath.Rel(p.sessions, ref.Path)
	if err != nil {
		return sessionPath{}, false
	}
	s, ok := sourceFrom(rel)
	s.dir = filepath.Join(p.sessions, s.dir)
	return s, ok
}

func (p *Provider) Inventory(ctx context.Context) (provider.Inventory, error) {
	inv, err := p.Layout.Inventory(ctx)
	if err != nil {
		return provider.Inventory{}, err
	}
	stamps := map[string]string{}
	for i, u := range inv.Units {
		if u.Mode != provider.Annotation {
			continue
		}
		project := projectOf(u.Ref.Path)
		stamp, ok := stamps[project]
		if !ok {
			if stamp, err = titleRunStamp(ctx, project); err != nil {
				return provider.Inventory{}, err
			}
			stamps[project] = stamp
		}
		inv.Units[i].Fingerprint = withTitleRuns(u.Fingerprint, stamp)
	}
	return inv, nil
}

func (p *Provider) Stat(ctx context.Context, ref model.SourceRef) (provider.Unit, error) {
	u, err := p.Layout.Stat(ctx, ref)
	if err != nil || u.Mode != provider.Annotation {
		return u, err
	}
	stamp, err := titleRunStamp(ctx, projectOf(ref.Path))
	if err != nil {
		return provider.Unit{}, err
	}
	u.Fingerprint = withTitleRuns(u.Fingerprint, stamp)
	return u, nil
}

func (p *Provider) Route(path string) provider.Route {
	if r := p.Layout.Route(path); len(r.Refs) > 0 {
		return r
	}
	project, ok := p.titleRunProject(path)
	if !ok {
		return provider.Route{}
	}
	entries, err := os.ReadDir(project)
	if err != nil {
		return provider.Route{}
	}
	var r provider.Route
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), titleRunPrefix) {
			continue
		}
		r.Refs = append(r.Refs, model.SourceRef{Agent: Agent, Path: filepath.Join(project, e.Name(), "state.json")})
	}
	return r
}

func (p *Provider) titleRunProject(path string) (string, bool) {
	rel, err := filepath.Rel(p.sessions, filepath.Clean(path))
	if err != nil {
		return "", false
	}
	parts := strings.SplitN(rel, string(filepath.Separator), 3)
	if len(parts) != 3 || parts[0] == "" || parts[0] == ".." || !strings.HasPrefix(parts[1], titleRunPrefix) || !slices.Contains(titleRunFiles, parts[2]) {
		return "", false
	}
	return filepath.Join(p.sessions, parts[0]), true
}

func projectOf(statePath string) string { return filepath.Dir(filepath.Dir(statePath)) }

func withTitleRuns(f model.Fingerprint, stamp string) model.Fingerprint {
	return f + model.Fingerprint("|title-runs:"+stamp)
}
