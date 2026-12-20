package kimi

import (
	"path/filepath"
	"runtime"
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

var (
	desktopDir = desktopDirectory()
	daimonDir  = filepath.Join(desktopDir, "daimon-share", "daimon")
)

func desktopDirectory() string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join("AppData", "Roaming", "kimi-desktop")
	case "linux":
		return filepath.Join(".config", "kimi-desktop")
	}
	return filepath.Join("Library", "Application Support", "kimi-desktop")
}

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	filesource.Layout
	sessions string
	queue    string
}

func New(home string) *Provider {
	desktop := filepath.Join(home, desktopDir)
	dataDir := filepath.Join(home, daimonDir, "runtime", "kimi-code", "home")
	p := &Provider{sessions: filepath.Join(dataDir, "sessions"), queue: filepath.Join(desktop, queueAssets)}
	p.Layout = filesource.Layout{
		Agent:   Agent,
		DataDir: dataDir,
		Watch:   p.sessions,
		Roots:   []string{p.sessions},
		Descend: func(_, rel string) bool { return descend(rel) },
		Match:   func(_, rel string) (filesource.Kind, bool) { s, ok := sourceFrom(rel); return s.kind, ok },
	}
	p.Sources = map[filesource.Kind]filesource.Source{
		wireSource:  {Parser: linefile.NewSource(transcripts{p}, linefile.Options{Catalog: Catalog})},
		stateSource: {Mode: provider.Annotation, Parser: filesource.WholeFile(p.parseState)},
	}
	return p
}

func (*Provider) Info() provider.Info {
	return provider.Info{Agent: Agent, DisplayName: "Kimi", ParserVersion: 1, Verified: "1.5", Coverage: coverage, SkillDir: filepath.Join(daimonDir, "skills")}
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
	_, rel, ok := p.Locate(ref)
	if !ok {
		return sessionPath{}, false
	}
	s, ok := sourceFrom(rel)
	s.dir = filepath.Join(p.sessions, s.dir)
	return s, ok
}
