package app

import (
	"context"

	"asx/internal/config"
	"asx/internal/provider/all"
)

type AgentInfo struct {
	Agent        string            `json:"agent"`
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
	for _, p := range all.Providers(cfg.Home) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		d, err := p.Detect(ctx)
		caps := p.Capabilities()
		row := AgentInfo{Agent: string(p.Agent()), Installed: d.Installed, DataDir: d.DataDir, Version: d.Version,
			Capabilities: AgentCapabilities{Model: caps.Model, Tokens: caps.Tokens, GitBranch: caps.GitBranch, Subagents: caps.Subagents}}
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
