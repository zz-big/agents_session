package service

import (
	"context"
	"errors"
	"fmt"

	"asx/internal/model"
)

type Integrations struct {
	Command CommandIntegration `json:"command"`
	Skills  []SkillIntegration `json:"skills"`
}

type CommandIntegration struct {
	State string `json:"state"`
	Path  string `json:"path"`
}

type SkillIntegration struct {
	Agent       model.Agent `json:"agent"`
	DisplayName string      `json:"displayName"`
	State       string      `json:"state"`
	Path        string      `json:"path"`
}

var errNoInstaller = fmt.Errorf("service: integrations: %w", errors.ErrUnsupported)

func (d *Desktop) Integrations(ctx context.Context) (Integrations, error) {
	if d.installer == nil {
		return Integrations{}, errNoInstaller
	}
	if err := ctx.Err(); err != nil {
		return Integrations{}, err
	}
	command, err := d.installer.CLIState()
	if err != nil {
		return Integrations{}, err
	}
	out := Integrations{Command: CommandIntegration{State: string(command), Path: d.installer.CLIPath()}, Skills: make([]SkillIntegration, 0, len(d.agents))}
	for _, a := range d.agents {
		state, err := d.installer.SkillState(a.Agent)
		if err != nil {
			return Integrations{}, err
		}
		path, _ := d.installer.SkillPath(a.Agent)
		out.Skills = append(out.Skills, SkillIntegration{Agent: a.Agent, DisplayName: a.DisplayName, State: string(state), Path: path})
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

func (d *Desktop) EnsureCommand(ctx context.Context) error {
	if d.installer == nil {
		return errNoInstaller
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return d.installer.InstallCLI()
}

func (d *Desktop) change(ctx context.Context, apply func() error) (Integrations, error) {
	if d.installer == nil {
		return Integrations{}, errNoInstaller
	}
	if err := ctx.Err(); err != nil {
		return Integrations{}, err
	}
	if err := apply(); err != nil {
		return Integrations{}, err
	}
	return d.Integrations(ctx)
}
