// Package claudecode reads Claude Code transcripts without modifying agent data.
package claudecode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
)

const Agent model.Agent = "claudecode"

var _ provider.Provider = (*Provider)(nil)

type Provider struct{ home string }

func New(home string) *Provider      { return &Provider{home: home} }
func (*Provider) Agent() model.Agent { return Agent }
func (*Provider) ParserVersion() int { return 2 }
func (*Provider) Capabilities() provider.Capabilities {
	return provider.Capabilities{Model: true, Tokens: true, GitBranch: true, Subagents: true}
}
func (p *Provider) root() string { return filepath.Join(p.home, ".claude", "projects") }

// Detect reads a recorded version, never invokes the agent. Empty installations
// are still installed; a version may be unknown until a transcript is present.
func (p *Provider) Detect(ctx context.Context) (provider.Detection, error) {
	d := provider.Detection{DataDir: filepath.Dir(p.root())}
	if err := ctx.Err(); err != nil {
		return d, err
	}
	fi, err := os.Stat(p.root())
	if os.IsNotExist(err) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	d.Installed = fi.IsDir()
	if !d.Installed {
		return d, nil
	}
	refs, err := p.Discover(ctx)
	if err != nil {
		return d, err
	}
	for _, ref := range refs {
		version, err := recordedVersion(ctx, ref.Path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return d, err
		}
		if version != "" {
			d.Version = &version
			break
		}
	}
	return d, nil
}

// versionLines bounds how far Detect reads into one transcript: nearly every
// record carries a version, so a file without one in its first lines is
// skipped rather than read to the end.
const versionLines = 64

func recordedVersion(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	scan := bufio.NewScanner(io.LimitReader(f, (1<<20)+1))
	scan.Buffer(make([]byte, 4096), (1<<20)+1)
	for n := 0; n < versionLines && scan.Scan(); n++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if len(scan.Bytes()) > 1<<20 {
			return "", nil
		}
		var r struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(scan.Bytes(), &r) == nil && r.Version != "" {
			return r.Version, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := scan.Err(); err != nil && !errors.Is(err, bufio.ErrTooLong) {
		return "", err
	}
	return "", nil
}
func (p *Provider) WatchRoots(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []string{p.root()}, nil
}

// Discover descends only into project directories and explicit subagents
// directories. Attachments, settings and other agent state are never traversed.
func (p *Provider) Discover(ctx context.Context) ([]model.SourceRef, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	projects, err := os.ReadDir(p.root())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var refs []model.SourceRef
	for _, project := range projects {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !project.IsDir() {
			continue
		}
		dir := filepath.Join(p.root(), project.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			path := filepath.Join(dir, entry.Name())
			if entry.IsDir() {
				children, err := os.ReadDir(filepath.Join(path, "subagents"))
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					return nil, err
				}
				for _, child := range children {
					if child.Type().IsRegular() {
						if ref, ok := p.SourceFor(filepath.Join(path, "subagents", child.Name())); ok {
							refs = append(refs, ref)
						}
					}
				}
			} else if entry.Type().IsRegular() {
				if ref, ok := p.SourceFor(path); ok {
					refs = append(refs, ref)
				}
			}
		}
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].Path < refs[j].Path })
	return refs, nil
}

// transcriptPath is the single interpretation of an accepted source path.
// Discovery, event mapping and cursor initialization use the same identity.
type transcriptPath struct {
	ref    model.SourceRef
	id     string
	parent *string
}

func (p *Provider) SourceFor(path string) (model.SourceRef, bool) {
	source, ok := p.transcript(path)
	return source.ref, ok
}
func (p *Provider) transcript(path string) (transcriptPath, bool) {
	path = filepath.Clean(path)
	rel, err := filepath.Rel(p.root(), path)
	if err != nil || filepath.IsAbs(rel) {
		return transcriptPath{}, false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if parts[0] == ".." {
		return transcriptPath{}, false
	}
	source := transcriptPath{ref: model.SourceRef{Agent: Agent, Path: path}}
	switch {
	case len(parts) == 2 && strings.HasSuffix(parts[1], ".jsonl") && parts[1] != ".jsonl":
		source.id = strings.TrimSuffix(parts[1], ".jsonl")
	case len(parts) == 4 && parts[2] == "subagents" && strings.HasPrefix(parts[3], "agent-") && strings.HasSuffix(parts[3], ".jsonl") && parts[3] != "agent-.jsonl":
		source.parent = pointer(parts[1])
		source.id = parts[1] + "/" + strings.TrimSuffix(parts[3], ".jsonl")
	default:
		return transcriptPath{}, false
	}
	return source, true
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
