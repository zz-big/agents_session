package deepseek

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
)

const Agent model.Agent = "deepseek"

const (
	sessionSource filesource.Kind = "session"
	sessionFile                   = "session.v4.jsonl.zstd"
	sessionPrefix                 = "session-"
)

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	filesource.Layout
	sessions string
}

func New(home string) *Provider {
	dataDir := filepath.Join(home, ".dsh")
	p := &Provider{sessions: filepath.Join(dataDir, "sessions")}
	p.Layout = filesource.Layout{
		Agent:   Agent,
		DataDir: dataDir,
		Watch:   p.sessions,
		Roots:   []string{p.sessions},
		Descend: func(_, rel string) bool { return len(strings.Split(rel, string(filepath.Separator))) <= 2 },
		Match: func(_, rel string) (filesource.Kind, bool) {
			_, ok := sessionFrom(rel)
			return sessionSource, ok
		},
		Mode: func(filesource.Kind) provider.Mode { return provider.Incremental },
	}
	return p
}

func (*Provider) Info() provider.Info {
	return provider.Info{Agent: Agent, DisplayName: "DeepSeek Harness", ParserVersion: 1, Coverage: coverage}
}

func sessionFrom(rel string) (string, bool) {
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) != 3 || parts[0] == "" || parts[2] != sessionFile || !strings.HasPrefix(parts[1], sessionPrefix) || len(parts[1]) == len(sessionPrefix) {
		return "", false
	}
	return parts[1], true
}

func (p *Provider) sessionID(ref model.SourceRef) (string, bool) {
	if _, ok := p.KindOf(ref); !ok {
		return "", false
	}
	rel, err := filepath.Rel(p.sessions, ref.Path)
	if err != nil {
		return "", false
	}
	return sessionFrom(rel)
}

func (p *Provider) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if _, ok := p.sessionID(ref); !ok {
		return provider.SourceProject{}, fmt.Errorf("deepseek: %w: not a session log", provider.ErrProjectUnknown)
	}
	project, err := linefile.Identify(ctx, ref, appendedZstd, transcripts{p})
	if err != nil {
		return provider.SourceProject{}, fmt.Errorf("deepseek: project metadata: %w", err)
	}
	return project, nil
}
