package app

import (
	"context"

	"asx/internal/config"
	"asx/internal/provider"
	"asx/internal/provider/all"
)

type AgentInfo struct {
	Agent        string            `json:"agent"`
	DisplayName  string            `json:"display_name"`
	Installed    bool              `json:"installed"`
	DataDir      string            `json:"data_dir"`
	Version      *string           `json:"version"`
	Capabilities AgentCapabilities `json:"capabilities"`
	Error        *string           `json:"error"`
}
type AgentCapabilities struct {
	Model     bool `json:"model"`
	Tokens    bool `json:"tokens"`
	GitBranch bool `json:"git_branch"`
	Subagents bool `json:"subagents"`
}

func Detect(ctx context.Context, cfg config.Config) ([]AgentInfo, error) {
	var out []AgentInfo
	for _, p := range all.Providers(all.Deps{Home: cfg.Home}) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		d, err := p.Detect(ctx)
		info := p.Info()
		cov := info.Coverage
		row := AgentInfo{Agent: string(info.Agent), DisplayName: info.DisplayName, Installed: d.Installed, DataDir: d.DataDir, Version: d.Version,
			Capabilities: AgentCapabilities{
				Model:     cov.Captures(provider.TurnModel),
				Tokens:    cov.Captures(provider.UsageTokens),
				GitBranch: cov.Captures(provider.SessionBranch),
				Subagents: cov.Captures(provider.SessionParent),
			}}
		if err != nil {
			message := err.Error()
			row.Error = &message
		}
		out = append(out, row)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
