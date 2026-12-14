package service

import (
	"context"

	"asx/internal/install"
	"asx/internal/model"
)

type Integrations struct {
	Command CommandIntegration `json:"command"`
	Skills  []SkillIntegration `json:"skills"`
}

type CommandIntegration struct {
	State install.State `json:"state"`
	Path  string        `json:"path"`
}

type SkillIntegration struct {
	Agent       model.Agent   `json:"agent"`
	DisplayName string        `json:"displayName"`
	State       install.State `json:"state"`
	Path        string        `json:"path"`
}

func (d *Desktop) Integrations(ctx context.Context) (Integrations, error) {
	if err := ctx.Err(); err != nil {
		return Integrations{}, err
	}
	command, err := d.installer.CLIState()
	if err != nil {
		return Integrations{}, err
	}
	out := Integrations{Command: CommandIntegration{State: command, Path: d.installer.CLIPath()}, Skills: make([]SkillIntegration, 0, len(d.agents))}
	for _, a := range d.agents {
		state, err := d.installer.SkillState(a.Agent)
		if err != nil {
			return Integrations{}, err
		}
		path, _ := d.installer.SkillPath(a.Agent)
		out.Skills = append(out.Skills, SkillIntegration{Agent: a.Agent, DisplayName: a.DisplayName, State: state, Path: path})
	}
	return out, nil
}

func (d *Desktop) InstallSkill(ctx context.Context, agent model.Agent) (Integrations, error) {
	return d.change(ctx, func() error {
		if err := d.installer.InstallCLI(); err != nil {
			return err
		}
		return d.installer.InstallSkill(agent)
	})
}

func (d *Desktop) RemoveSkill(ctx context.Context, agent model.Agent) (Integrations, error) {
	return d.change(ctx, func() error { return d.installer.RemoveSkill(agent) })
}

func EnsureCommand(ctx context.Context, d *Desktop) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return d.installer.InstallCLI()
}

func (d *Desktop) change(ctx context.Context, apply func() error) (Integrations, error) {
	if err := ctx.Err(); err != nil {
		return Integrations{}, err
	}
	if err := apply(); err != nil {
		return Integrations{}, err
	}
	return d.Integrations(ctx)
}
