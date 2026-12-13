package grokbuild

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
)

const Agent model.Agent = "grokbuild"

const (
	transcriptSource filesource.Kind = "transcript"
	metaSource       filesource.Kind = "meta"
)

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	native, legacy                           filesource.Layout
	dataDir, projects, oldProjects, sessions string
}

func New(home string) *Provider {
	dataDir := filepath.Join(home, ".grok", "agent-host-daemon")
	p := &Provider{
		dataDir:     dataDir,
		projects:    filepath.Join(dataDir, "projects"),
		sessions:    filepath.Join(dataDir, "sessions"),
		oldProjects: filepath.Join(home, ".cursor", "projects"),
	}
	p.native = filesource.Layout{
		Agent:   Agent,
		DataDir: dataDir,
		Watch:   dataDir,
		Roots:   []string{p.projects, p.sessions},
		Descend: p.descend,
		Match:   p.match,
		Mode:    modeOf,
	}
	p.legacy = filesource.Layout{
		Agent:   Agent,
		DataDir: p.oldProjects,
		Watch:   p.oldProjects,
		Roots:   []string{p.oldProjects},
		Descend: p.descend,
		Match:   p.match,
	}
	transcript := linefile.Bind(transcripts{p}, linefile.Options{Catalog: &Catalog})
	p.native.Sources = map[filesource.Kind]linefile.Source{transcriptSource: transcript, metaSource: filesource.Whole(p.parseMeta)}
	p.legacy.Sources = map[filesource.Kind]linefile.Source{transcriptSource: transcript}
	return p
}

func (p *Provider) layoutOf(ref model.SourceRef) filesource.Layout {
	if _, ok := p.legacy.KindOf(ref); ok {
		return p.legacy
	}
	return p.native
}

func (p *Provider) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	return p.layoutOf(ref).Parse(ctx, ref, cur, lim)
}

func (p *Provider) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	return p.layoutOf(ref).Identify(ctx, ref)
}

func (p *Provider) CatalogFor(ref model.SourceRef) (linefile.Catalog, linefile.Decoder, bool) {
	return p.layoutOf(ref).CatalogFor(ref)
}

func (p *Provider) Catalogs() []linefile.Catalog { return p.native.Catalogs() }

func (p *Provider) descend(root, rel string) bool {
	if root == p.sessions {
		return !strings.ContainsRune(rel, filepath.Separator)
	}
	return descendProjects(rel)
}

func (p *Provider) match(root, rel string) (filesource.Kind, bool) {
	if root == p.sessions {
		_, ok := metaFrom(rel)
		return metaSource, ok
	}
	_, ok := transcriptFrom(rel)
	return transcriptSource, ok
}

func modeOf(kind filesource.Kind) provider.Mode {
	if kind == metaSource {
		return provider.Annotation
	}
	return provider.Incremental
}

func metaFrom(rel string) (string, bool) {
	id, name, ok := strings.Cut(rel, string(filepath.Separator))
	return id, ok && id != "" && name == "meta.json"
}

func (*Provider) Info() provider.Info {
	return provider.Info{Agent: Agent, DisplayName: "Grok Build", ParserVersion: 1, Coverage: coverage}
}

func (p *Provider) Detect(ctx context.Context) (provider.Detection, error) {
	d := provider.Detection{DataDir: p.dataDir}
	for _, l := range []filesource.Layout{p.native, p.legacy} {
		found, err := l.Detect(ctx)
		if err != nil {
			return d, err
		}
		d.Installed = d.Installed || found.Installed
	}
	return d, nil
}

func (p *Provider) Inventory(ctx context.Context) (provider.Inventory, error) {
	native, err := p.native.Inventory(ctx)
	if err != nil {
		return provider.Inventory{}, err
	}
	legacy, err := p.legacy.Inventory(ctx)
	if err != nil {
		return provider.Inventory{}, err
	}
	migrated := map[string]bool{}
	for _, u := range native.Units {
		if source, ok := p.transcript(u.Ref.Path); ok {
			migrated[source.id] = true
		}
	}
	out := provider.Inventory{Units: native.Units, Watch: append(native.Watch, legacy.Watch...)}
	for _, u := range legacy.Units {
		if source, ok := p.transcript(u.Ref.Path); ok && !(source.parent == nil && migrated[source.id]) {
			out.Units = append(out.Units, u)
		}
	}
	return out, nil
}

func (p *Provider) Route(path string) provider.Route {
	source, ok := p.transcript(path)
	if !ok {
		return p.native.Route(path)
	}
	if source.parent != nil {
		return provider.Route{Refs: []model.SourceRef{source.ref}}
	}
	if source.legacy {
		native, err := find(p.projects, source.id)
		if err != nil {
			return provider.Route{Rescan: true}
		}
		if native != "" {
			return provider.Route{}
		}
		return provider.Route{Refs: []model.SourceRef{source.ref}}
	}
	legacy, err := find(p.oldProjects, source.id)
	if err != nil {
		return provider.Route{Rescan: true}
	}
	refs := []model.SourceRef{source.ref}
	if legacy != "" {
		refs = append(refs, model.SourceRef{Agent: Agent, Path: legacy})
	}
	return provider.Route{Refs: refs}
}

func (p *Provider) Stat(ctx context.Context, ref model.SourceRef) (provider.Unit, error) {
	source, ok := p.transcript(ref.Path)
	if !ok {
		return p.native.Stat(ctx, ref)
	}
	if source.ref != ref {
		return provider.Unit{}, fmt.Errorf("grokbuild: not a source: %s: %w", ref.Path, provider.ErrBroken)
	}
	if !source.legacy {
		return p.native.Stat(ctx, ref)
	}
	if source.parent == nil {
		native, err := find(p.projects, source.id)
		if err != nil {
			return provider.Unit{}, err
		}
		if native != "" {
			return provider.Unit{}, fmt.Errorf("grokbuild: %s moved to %s: %w", ref.Path, p.projects, fs.ErrNotExist)
		}
	}
	return p.legacy.Stat(ctx, ref)
}

func find(root, id string) (string, error) {
	projects, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	for _, d := range projects {
		if !d.IsDir() {
			continue
		}
		path := filepath.Join(root, d.Name(), "agent-transcripts", id, id+".jsonl")
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() {
			return path, nil
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	return "", nil
}

func descendProjects(rel string) bool {
	parts := strings.Split(rel, string(filepath.Separator))
	switch len(parts) {
	case 1:
		return true
	case 2:
		return parts[1] == "agent-transcripts"
	case 3:
		return true
	case 4:
		return parts[3] == "subagents"
	}
	return false
}

type transcriptPath struct {
	ref     model.SourceRef
	id      string
	project string
	parent  *string
	legacy  bool
}

func (p *Provider) transcript(path string) (transcriptPath, bool) {
	for _, root := range []string{p.projects, p.oldProjects} {
		rel, err := filepath.Rel(root, filepath.Clean(path))
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		source, ok := transcriptFrom(rel)
		if !ok {
			return transcriptPath{}, false
		}
		source.ref = model.SourceRef{Agent: Agent, Path: filepath.Join(root, rel)}
		source.legacy = root == p.oldProjects
		return source, true
	}
	return transcriptPath{}, false
}

func transcriptFrom(rel string) (transcriptPath, bool) {
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) < 4 || parts[0] == "" || parts[1] != "agent-transcripts" || parts[2] == "" {
		return transcriptPath{}, false
	}
	stem, ok := strings.CutSuffix(parts[len(parts)-1], ".jsonl")
	if !ok || stem == "" {
		return transcriptPath{}, false
	}
	source := transcriptPath{project: parts[0], id: stem}
	switch {
	case len(parts) == 4 && stem == parts[2]:
	case len(parts) == 5 && parts[3] == "subagents" && stem != parts[2]:
		source.parent = new(parts[2])
	default:
		return transcriptPath{}, false
	}
	return source, true
}
