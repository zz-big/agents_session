package codex

import (
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/filesource"
)

const Agent model.Agent = "codex"

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	filesource.Layout
	root string
}

func New(home string) *Provider {
	root := filepath.Join(home, ".codex")
	return &Provider{
		root: root,
		Layout: filesource.Layout{
			Agent:   Agent,
			DataDir: root,
			Watch:   root,
			Roots:   []string{filepath.Join(root, "sessions"), filepath.Join(root, "archived_sessions")},
			Files:   []string{filepath.Join(root, "session_index.jsonl")},
			Match:   isRollout,
		},
	}
}

func (*Provider) Info() provider.Info {
	return provider.Info{
		Agent:         Agent,
		DisplayName:   "Codex",
		ParserVersion: 6,
		Capabilities:  provider.Capabilities{Model: true, Tokens: true, GitBranch: true, Subagents: true},
	}
}

func (p *Provider) index() string { return filepath.Join(p.root, "session_index.jsonl") }

func isRollout(_, rel string) bool {
	base := filepath.Base(rel)
	return strings.HasPrefix(base, "rollout-") && (strings.HasSuffix(base, ".jsonl") || strings.HasSuffix(base, ".jsonl.zst"))
}
