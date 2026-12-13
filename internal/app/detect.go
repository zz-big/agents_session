package app

import (
	"context"

	"asx/internal/config"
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
	for _, p := range all.Providers(cfg.Home) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		d, err := p.Detect(ctx)
		info := p.Info()
		caps := info.Capabilities
		row := AgentInfo{Agent: string(info.Agent), DisplayName: info.DisplayName, Installed: d.Installed, DataDir: d.DataDir, Version: d.Version,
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
