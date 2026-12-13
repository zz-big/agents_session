package grokbuild

import (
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
	transcript := linefile.NewSource(transcripts{p}, linefile.Options{Catalog: Catalog})
	p.native.Sources = map[filesource.Kind]linefile.Source{transcriptSource: transcript, metaSource: filesource.WholeFile(p.parseMeta)}
	p.legacy.Sources = map[filesource.Kind]linefile.Source{transcriptSource: transcript}
	return p
}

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
