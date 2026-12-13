package all

import (
	"context"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/claudecode"
	"asx/internal/provider/codex"
	"asx/internal/provider/linefile"
)

func registered(home string) []provider.Provider {
	return []provider.Provider{codex.New(home), claudecode.New(home)}
}

func Providers(home string) []provider.Provider {
	var out []provider.Provider
	for _, p := range registered(home) {
		out = append(out, guard(p))
	}
	return out
}

func Census(ctx context.Context, home string) (map[model.Agent]*linefile.Census, error) {
	out := map[model.Agent]*linefile.Census{}
	for _, p := range Providers(home) {
		c, ok := p.(linefile.Cataloged)
		if !ok {
			continue
		}
		agent := p.Info().Agent
		d, err := p.Detect(ctx)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", agent, err)
		}
		if !d.Installed {
			continue
		}
		refs, err := p.Discover(ctx)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", agent, err)
		}
		census := linefile.NewCensus()
		for _, ref := range refs {
			catalog, dec, ok := c.CatalogFor(ref)
			if !ok {
				continue
			}
			if err := catalog.Count(ctx, ref.Path, dec, census); err != nil {
				return nil, fmt.Errorf("%s: %w", agent, err)
			}
		}
		out[agent] = census
	}
	return out, nil
}
