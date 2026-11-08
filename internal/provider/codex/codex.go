// Package codex reads local Codex rollout files without modifying them.
package codex

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
)

const Agent model.Agent = "codex"

var _ provider.Provider = (*Provider)(nil)

type Provider struct{ home string }

func New(home string) *Provider      { return &Provider{home: home} }
func (*Provider) Agent() model.Agent { return Agent }
func (*Provider) ParserVersion() int { return 3 }
func (*Provider) Capabilities() provider.Capabilities {
	return provider.Capabilities{Model: true, Tokens: true, GitBranch: true, Subagents: true}
}
func (p *Provider) root() string { return filepath.Join(p.home, ".codex") }
func (p *Provider) Detect(ctx context.Context) (provider.Detection, error) {
	if err := ctx.Err(); err != nil {
		return provider.Detection{}, err
	}
	fi, err := os.Stat(p.root())
	d := provider.Detection{DataDir: p.root()}
	if os.IsNotExist(err) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	d.Installed = fi.IsDir()
	return d, nil
}
func (p *Provider) WatchRoots(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []string{p.root()}, nil
}
func (p *Provider) Discover(ctx context.Context) ([]model.SourceRef, error) {
	var refs []model.SourceRef
	for _, dir := range []string{"sessions", "archived_sessions"} {
		err := filepath.WalkDir(filepath.Join(p.root(), dir), func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if !d.IsDir() && d.Type()&os.ModeSymlink == 0 {
				if ref, ok := p.SourceFor(path); ok {
					refs = append(refs, ref)
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(p.index()); err == nil {
		refs = append(refs, model.SourceRef{Agent: Agent, Path: p.index()})
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].Path < refs[j].Path })
	return refs, nil
}

// index is the title list Codex keeps beside the rollouts; it is its own
// source and produces only model.SessionTitle records.
func (p *Provider) index() string { return filepath.Join(p.root(), "session_index.jsonl") }
func (p *Provider) SourceFor(path string) (model.SourceRef, bool) {
	path = filepath.Clean(path)
	if path == p.index() {
		return model.SourceRef{Agent: Agent, Path: path}, true
	}
	for _, dir := range []string{"sessions", "archived_sessions"} {
		rel, err := filepath.Rel(filepath.Join(p.root(), dir), path)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) && strings.HasPrefix(filepath.Base(path), "rollout-") && (strings.HasSuffix(path, ".jsonl") || strings.HasSuffix(path, ".jsonl.zst")) {
			return model.SourceRef{Agent: Agent, Path: path}, true
		}
	}
	return model.SourceRef{}, false
}
func (*Provider) Fingerprint(ctx context.Context, ref model.SourceRef) (model.Fingerprint, error) {
	if err := ctx.Err(); err != nil {
		return model.Fingerprint{}, err
	}
	fi, err := os.Stat(ref.Path)
	if err != nil {
		return model.Fingerprint{}, err
	}
	return model.Fingerprint{Size: fi.Size(), ModTime: fi.ModTime()}, nil
}
