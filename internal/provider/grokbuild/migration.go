package grokbuild

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
)

func (p *Provider) layoutOf(ref model.SourceRef) filesource.Layout {
	if _, ok := p.legacy.KindOf(ref); ok {
		return p.legacy
	}
	return p.native
}

func (p *Provider) Parse(ctx context.Context, ref model.SourceRef, cur model.Cursor, lim provider.Limits) (provider.ParseResult, error) {
	if source, ok := p.transcript(ref.Path); ok && source.ref == ref {
		reader, err := p.openTranscript(source)
		if err != nil {
			return provider.ParseResult{}, err
		}
		return reader.Parse(ctx, ref, cur, lim)
	}
	return p.layoutOf(ref).Parse(ctx, ref, cur, lim)
}

func (p *Provider) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if source, ok := p.transcript(ref.Path); ok && source.ref == ref {
		reader, err := p.openTranscript(source)
		if err != nil {
			return provider.SourceProject{}, err
		}
		return reader.Identify(ctx, ref)
	}
	return p.layoutOf(ref).Identify(ctx, ref)
}

func (p *Provider) openTranscript(source transcriptPath) (linefile.Source, error) {
	parent, err := p.parentOf(source)
	if err != nil {
		return nil, err
	}
	t := transcripts{p: p, parent: parent}
	if parent == nil {
		t.workspace, err = p.workspace(source.id)
		if err != nil {
			return nil, err
		}
	}
	return linefile.NewSource(t, linefile.Options{Catalog: Catalog}), nil
}

func (p *Provider) CatalogFor(ref model.SourceRef) (linefile.Catalog, linefile.Decoder, bool) {
	return p.layoutOf(ref).CatalogFor(ref)
}

func (p *Provider) CountKinds(ctx context.Context, into *linefile.Census) error {
	inv, err := p.Inventory(ctx)
	if err != nil {
		return err
	}
	return linefile.CountUnits(ctx, inv.Units, p.CatalogFor, into)
}

func (p *Provider) Catalogs() []linefile.Catalog { return p.native.Catalogs() }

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
		if source, ok := p.transcript(u.Ref.Path); ok && !migrated[source.id] {
			out.Units = append(out.Units, u)
		}
	}
	for i, u := range out.Units {
		out.Units[i] = p.withWorkspaceStamp(u)
	}
	return out, nil
}

func (p *Provider) Route(path string) provider.Route {
	source, ok := p.transcript(path)
	if !ok {
		route := p.native.Route(path)
		id, meta := p.metaRef(model.SourceRef{Agent: Agent, Path: filepath.Clean(path)})
		if !meta {
			return route
		}
		transcript, err := find(p.projects, id)
		if err == nil && transcript == "" {
			transcript, err = find(p.oldProjects, id)
		}
		if err != nil {
			return provider.Route{Rescan: true}
		}
		if transcript != "" {
			route.Refs = append(route.Refs, model.SourceRef{Agent: Agent, Path: transcript})
		}
		return route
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
		u, err := p.native.Stat(ctx, ref)
		if err != nil {
			return u, err
		}
		return p.withWorkspaceStamp(u), nil
	}
	native, err := find(p.projects, source.id)
	if err != nil {
		return provider.Unit{}, err
	}
	if native != "" {
		return provider.Unit{}, fmt.Errorf("grokbuild: %s moved to %s: %w", ref.Path, p.projects, fs.ErrNotExist)
	}
	u, err := p.legacy.Stat(ctx, ref)
	if err != nil {
		return u, err
	}
	return p.withWorkspaceStamp(u), nil
}

func (p *Provider) parentOf(source transcriptPath) (*string, error) {
	if source.parent != nil || source.legacy {
		return source.parent, nil
	}
	path, err := find(p.oldProjects, source.id)
	if err != nil {
		return nil, err
	}
	legacy, _ := p.transcript(path)
	return legacy.parent, nil
}

func find(root, id string) (string, error) {
	projects, err := directories(root)
	if err != nil {
		return "", err
	}
	for _, project := range projects {
		transcripts := filepath.Join(project, "agent-transcripts")
		parents, err := directories(transcripts)
		if err != nil {
			return "", err
		}
		var candidates []string
		for _, parent := range parents {
			candidates = append(candidates, filepath.Join(parent, "subagents", id+".jsonl"))
		}
		candidates = append(candidates, filepath.Join(transcripts, id, id+".jsonl"))
		for _, path := range candidates {
			info, err := os.Stat(path)
			if err == nil && info.Mode().IsRegular() {
				return path, nil
			}
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return "", err
			}
		}
	}
	return "", nil
}

func directories(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, filepath.Join(root, e.Name()))
		}
	}
	return out, nil
}
