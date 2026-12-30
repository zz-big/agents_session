package pi

import (
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
)

const Agent model.Agent = "pi"

const (
	sessionSource filesource.Kind = "session"
	logVersion                    = "3"
)

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	filesource.Layout
	sessions string
}

func New(home string) *Provider {
	dataDir := filepath.Join(home, ".pi", "agent")
	p := &Provider{sessions: filepath.Join(dataDir, "sessions")}
	p.Layout = filesource.Layout{
		Agent:   Agent,
		DataDir: dataDir,
		Watch:   p.sessions,
		Roots:   []string{p.sessions},
		Descend: func(_, rel string) bool { return len(strings.Split(rel, string(filepath.Separator))) == 1 },
		Match: func(_, rel string) (filesource.Kind, bool) {
			_, ok := sessionFrom(rel)
			return sessionSource, ok
		},
		Sources: map[filesource.Kind]filesource.Source{
			sessionSource: {Parser: linefile.NewSource(transcripts{p}, linefile.Options{Catalog: Catalog})},
		},
	}
	return p
}

func (*Provider) Info() provider.Info {
	return provider.Info{
		Agent:         Agent,
		DisplayName:   "Pi",
		ParserVersion: 1,
		Verified:      logVersion,
		Coverage:      coverage,
		SkillDir:      filepath.Join(".pi", "agent", "skills"),
	}
}

func sessionFrom(rel string) (string, bool) {
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) != 2 || parts[0] == "" || !strings.HasSuffix(parts[1], ".jsonl") || parts[1] == ".jsonl" {
		return "", false
	}
	return sessionIDFromName(parts[1]), true
}

func sessionIDFromName(name string) string {
	stem := strings.TrimSuffix(name, ".jsonl")
	if _, id, ok := strings.Cut(stem, "_"); ok && id != "" {
		return id
	}
	return stem
}

func parentSessionID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if i := strings.LastIndexAny(raw, "/\\"); i >= 0 {
		raw = raw[i+1:]
	}
	return sessionIDFromName(raw)
}

func (p *Provider) sessionID(ref model.SourceRef) (string, bool) {
	_, rel, ok := p.Locate(ref)
	if !ok {
		return "", false
	}
	return sessionFrom(rel)
}
