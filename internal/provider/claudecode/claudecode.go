package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
)

const Agent model.Agent = "claudecode"

const (
	transcriptSource filesource.Kind = "transcript"
	metaSource       filesource.Kind = "meta"
)

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	filesource.Layout
	root string
}

func New(home string) *Provider {
	root := filepath.Join(home, ".claude", "projects")
	p := &Provider{root: root}
	p.Layout = filesource.Layout{
		Agent:   Agent,
		DataDir: filepath.Dir(root),
		Watch:   root,
		Roots:   []string{root},
		Descend: descendProjects,
		Match:   matchSource,
		Version: firstRecordedVersion,
		Sources: map[filesource.Kind]filesource.Source{
			transcriptSource: {Parser: linefile.NewSource(transcripts{p}, linefile.Options{Catalog: Catalog})},
			metaSource:       {Mode: provider.Annotation, Parser: filesource.WholeFile(p.parseMeta)},
		},
	}
	return p
}

func (*Provider) Info() provider.Info {
	return provider.Info{
		Agent:         Agent,
		DisplayName:   "Claude Code",
		ParserVersion: 1,
		Coverage:      coverage,
		SkillDir:      filepath.Join(".claude", "skills"),
	}
}

func matchSource(_, rel string) (filesource.Kind, bool) {
	if _, ok := metaFrom(rel); ok {
		return metaSource, true
	}
	_, ok := transcriptFrom(rel)
	return transcriptSource, ok
}

func metaFrom(rel string) (string, bool) {
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) != 4 || parts[2] != "subagents" || !strings.HasPrefix(parts[3], "agent-") || !strings.HasSuffix(parts[3], ".meta.json") || parts[3] == "agent-.meta.json" {
		return "", false
	}
	return parts[1] + "/" + strings.TrimSuffix(parts[3], ".meta.json"), true
}

func descendProjects(_, rel string) bool {
	parts := strings.Split(rel, string(filepath.Separator))
	return len(parts) <= 2 || (len(parts) == 3 && parts[2] == "subagents")
}

func firstRecordedVersion(ctx context.Context, refs []model.SourceRef) (*string, error) {
	for _, ref := range refs {
		version, err := recordedVersion(ctx, ref.Path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if version != "" {
			return &version, nil
		}
	}
	return nil, nil
}

func recordedVersion(ctx context.Context, path string) (string, error) {
	var version string
	_, err := linefile.Head(ctx, path, nil, func(_ int64, line []byte) bool {
		var r struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(line, &r) == nil && r.Version != "" {
			version = r.Version
			return true
		}
		return false
	})
	return version, err
}

type transcriptPath struct {
	ref    model.SourceRef
	id     string
	parent *string
}

func (p *Provider) transcript(path string) (transcriptPath, bool) {
	root, rel, ok := p.Rel(path)
	if !ok || root != p.root {
		return transcriptPath{}, false
	}
	source, ok := transcriptFrom(rel)
	if !ok {
		return transcriptPath{}, false
	}
	source.ref = model.SourceRef{Agent: Agent, Path: filepath.Join(root, rel)}
	return source, true
}

func transcriptFrom(rel string) (transcriptPath, bool) {
	parts := strings.Split(rel, string(filepath.Separator))
	var source transcriptPath
	switch {
	case len(parts) == 2 && strings.HasSuffix(parts[1], ".jsonl") && parts[1] != ".jsonl":
		source.id = strings.TrimSuffix(parts[1], ".jsonl")
	case len(parts) == 4 && parts[2] == "subagents" && strings.HasPrefix(parts[3], "agent-") && strings.HasSuffix(parts[3], ".jsonl") && parts[3] != "agent-.jsonl":
		source.parent = new(parts[1])
		source.id = parts[1] + "/" + strings.TrimSuffix(parts[3], ".jsonl")
	default:
		return transcriptPath{}, false
	}
	return source, true
}
