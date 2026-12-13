package codex

import (
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/filesource"
	"asx/internal/provider/linefile"
)

const Agent model.Agent = "codex"

var _ provider.Provider = (*Provider)(nil)

const (
	rolloutSource filesource.Kind = "rollout"
	zstdSource    filesource.Kind = "rollout_zstd"
	indexSource   filesource.Kind = "session_index"
)

type Provider struct {
	filesource.Layout
}

func New(home string) *Provider {
	root := filepath.Join(home, ".codex")
	return &Provider{
		Layout: filesource.Layout{
			Agent:   Agent,
			DataDir: root,
			Watch:   root,
			Roots:   []string{filepath.Join(root, "sessions"), filepath.Join(root, "archived_sessions")},
			Files:   []filesource.File{{Path: filepath.Join(root, "session_index.jsonl"), Kind: indexSource}},
			Match:   isRollout,
			Mode:    modeOf,
			Sources: map[filesource.Kind]linefile.Source{
				rolloutSource: linefile.NewSource(rollouts{}, linefile.Options{Catalog: Catalog}),
				zstdSource:    linefile.NewSource(rollouts{}, linefile.Options{Decoder: linefile.Zstd, Catalog: Catalog}),
				indexSource:   linefile.NewSource(sessionIndex{}, linefile.Options{}),
			},
		},
	}
}

func (*Provider) Info() provider.Info {
	return provider.Info{
		Agent:         Agent,
		DisplayName:   "Codex",
		ParserVersion: 6,
		Coverage:      coverage,
	}
}

func modeOf(kind filesource.Kind) provider.Mode {
	if kind == indexSource {
		return provider.Annotation
	}
	return provider.Incremental
}

func isRollout(_, rel string) (filesource.Kind, bool) {
	base := filepath.Base(rel)
	switch {
	case !strings.HasPrefix(base, "rollout-"):
		return "", false
	case strings.HasSuffix(base, ".jsonl"):
		return rolloutSource, true
	case strings.HasSuffix(base, ".jsonl.zst"):
		return zstdSource, true
	}
	return "", false
}
