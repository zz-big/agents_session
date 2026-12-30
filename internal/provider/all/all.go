package all

import (
	"context"
	"fmt"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/antigravity"
	"asx/internal/provider/claudecode"
	"asx/internal/provider/codex"
	"asx/internal/provider/dbsource"
	"asx/internal/provider/deepseek"
	"asx/internal/provider/grokbuild"
	"asx/internal/provider/kimi"
	"asx/internal/provider/linefile"
	"asx/internal/provider/opencode"
	"asx/internal/provider/pi"
)

type Deps struct {
	Home      string
	Snapshots dbsource.Snapshots
}

func registered(d Deps) []provider.Provider {
	return []provider.Provider{codex.New(d.Home), claudecode.New(d.Home), opencode.New(d.Home, d.Snapshots), grokbuild.New(d.Home), kimi.New(d.Home), deepseek.New(d.Home), antigravity.New(d.Home, d.Snapshots), pi.New(d.Home)}
}

func Providers(d Deps) []provider.Provider {
	var out []provider.Provider
	for _, p := range registered(d) {
		out = append(out, guard(p))
	}
	return out
}

func Census(ctx context.Context, d Deps) (map[model.Agent]*linefile.Census, error) {
	return census(ctx, Providers(d))
}

func census(ctx context.Context, ps []provider.Provider) (map[model.Agent]*linefile.Census, error) {
	out := map[model.Agent]*linefile.Census{}
	for _, p := range ps {
		c, ok := p.(linefile.Counted)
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

func countKinds(ctx context.Context, p provider.Provider, c linefile.Counted) (_ *linefile.Census, err error) {
	defer guarded{p}.contain("Census", &err)
	agent := p.Info().Agent
	d, err := p.Detect(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", agent, err)
	}
	if !d.Installed {
		return nil, nil
	}
	census := linefile.NewCensus()
	if err := c.CountKinds(ctx, census); err != nil {
		return nil, fmt.Errorf("%s: %w", agent, err)
	}
	return census, nil
}
