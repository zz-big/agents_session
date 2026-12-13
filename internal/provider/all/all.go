package all

import (
	"context"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/claudecode"
	"asx/internal/provider/codex"
	"asx/internal/provider/deepseek"
	"asx/internal/provider/grokbuild"
	"asx/internal/provider/kimi"
	"asx/internal/provider/linefile"
	"asx/internal/provider/opencode"
)

type Deps struct {
	Home      string
	Snapshots opencode.Snapshots
}

func registered(d Deps) []provider.Provider {
	return []provider.Provider{codex.New(d.Home), claudecode.New(d.Home), opencode.New(d.Home, d.Snapshots), grokbuild.New(d.Home), kimi.New(d.Home), deepseek.New(d.Home)}
}

func Providers(d Deps) []provider.Provider {
	var out []provider.Provider
	for _, p := range registered(d) {
		out = append(out, guard(p))
	}
	return out
}

func Census(ctx context.Context, home string) (map[model.Agent]*linefile.Census, error) {
	return census(ctx, Providers(Deps{Home: home}))
}

func census(ctx context.Context, ps []provider.Provider) (map[model.Agent]*linefile.Census, error) {
	out := map[model.Agent]*linefile.Census{}
	for _, p := range ps {
		c, ok := p.(linefile.Cataloged)
		if !ok {
			continue
		}
		counted, err := countKinds(ctx, p, c)
		if err != nil {
			return nil, err
		}
		if counted != nil {
			out[p.Info().Agent] = counted
		}
	}
	return out, nil
}

func countKinds(ctx context.Context, p provider.Provider, c linefile.Cataloged) (_ *linefile.Census, err error) {
	defer guarded{p}.contain("Census", &err)
	agent := p.Info().Agent
	d, err := p.Detect(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", agent, err)
	}
	if !d.Installed {
		return nil, nil
	}
	inv, err := p.Inventory(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", agent, err)
	}
	census := linefile.NewCensus()
	for _, u := range inv.Units {
		catalog, dec, ok := c.CatalogFor(u.Ref)
		if !ok {
			continue
		}
		if err := catalog.Count(ctx, u.Ref.Path, dec, census); err != nil {
			return nil, fmt.Errorf("%s: %w", agent, err)
		}
	}
	return census, nil
}
