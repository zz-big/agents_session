package codex

import (
	"context"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

func (p *Provider) Identify(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if kind, _ := p.KindOf(ref); kind != rolloutSource {
		return provider.SourceProject{}, fmt.Errorf("codex: %w: not a rollout", provider.ErrProjectUnknown)
	}
	project, err := linefile.Identify(ctx, ref, decoder(ref.Path), rollouts{})
	if err != nil {
		return provider.SourceProject{}, fmt.Errorf("codex: project metadata: %w", err)
	}
	return project, nil
}

func (rollouts) Identity(c *checkpoint) (model.Session, bool) { return c.Session, c.OwnHeader }

func (sessionIndex) Identity(*indexCheckpoint) (model.Session, bool) { return model.Session{}, false }
