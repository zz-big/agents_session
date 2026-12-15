package antigravity

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/dbsource"
	"asx/internal/provider/filesource"
)

const Agent model.Agent = "antigravity"

const (
	transcriptSource filesource.Kind = "transcript"
	summariesName                    = "conversation_summaries.db"
)

var apps = []string{"antigravity", "antigravity-cli"}

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	filesource.Layout
	snaps  dbsource.Snapshots
	mu     sync.Mutex
	listed map[string]listing
}

func New(home string, snaps dbsource.Snapshots) *Provider {
	dir := filepath.Join(home, ".gemini")
	p := &Provider{snaps: snaps, listed: map[string]listing{}}
	p.Layout = filesource.Layout{Agent: Agent, DataDir: filepath.Join(dir, apps[0]), Watch: dir, Descend: descend, Match: match}
	for _, app := range apps {
		p.Roots = append(p.Roots, filepath.Join(dir, app))
	}
	p.Sources = map[filesource.Kind]filesource.Source{transcriptSource: {Parser: sessions{p}}}
	return p
}

func (*Provider) Info() provider.Info {
	return provider.Info{Agent: Agent, DisplayName: "Antigravity", ParserVersion: 1, Coverage: coverage, SkillDir: filepath.Join(".gemini", "config", "skills")}
}

var transcriptPattern = []string{"brain", "*", ".system_generated", "logs", "transcript_full.jsonl"}

func matches(parts []string) bool {
	for i, part := range parts {
		if want := transcriptPattern[i]; part == "" || want != "*" && part != want {
			return false
		}
	}
	return true
}

func descend(_, rel string) bool {
	parts := strings.Split(rel, string(filepath.Separator))
	return len(parts) < len(transcriptPattern) && matches(parts)
}

func match(_, rel string) (filesource.Kind, bool) {
	parts := strings.Split(rel, string(filepath.Separator))
	return transcriptSource, len(parts) == len(transcriptPattern) && matches(parts)
}

func (p *Provider) session(ref model.SourceRef) (root, id string, ok bool) {
	_, rel, ok := p.Locate(ref)
	if !ok {
		return "", "", false
	}
	root, _, _ = p.Rel(ref.Path)
	return root, strings.Split(rel, string(filepath.Separator))[1], true
}

func (p *Provider) Detect(ctx context.Context) (provider.Detection, error) {
	d := provider.Detection{DataDir: p.DataDir}
	for _, root := range p.Roots {
		app := p.Layout
		app.Watch = root
		found, err := app.Detect(ctx)
		if err != nil {
			return d, err
		}
		if found.Installed && !d.Installed {
			d.Installed, d.DataDir = true, root
		}
	}
	return d, nil
}

func (p *Provider) Route(path string) provider.Route {
	path = filepath.Clean(path)
	for _, root := range p.Roots {
		if slices.Contains(p.database(root).Files(), path) {
			return p.sessionsUnder(root)
		}
	}
	return p.Layout.Route(path)
}

func (p *Provider) sessionsUnder(root string) provider.Route {
	brain := filepath.Join(root, transcriptPattern[0])
	entries, err := os.ReadDir(brain)
	if err != nil {
		return provider.Route{Rescan: !errors.Is(err, fs.ErrNotExist)}
	}
	var route provider.Route
	for _, e := range entries {
		path := filepath.Join(append([]string{brain, e.Name()}, transcriptPattern[2:]...)...)
		route.Refs = append(route.Refs, p.Layout.Route(path).Refs...)
	}
	return route
}
