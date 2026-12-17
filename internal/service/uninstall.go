package service

import (
	"context"
	"errors"
	"time"

	"asx/internal/install"
)

const signOutTimeout = 30 * time.Second

type UninstallRequest struct {
	DeleteData  bool `json:"deleteData"`
	SkipSignOut bool `json:"skipSignOut"`
}

type UninstallResult struct {
	SignOutError string `json:"signOutError"`
	TrashError   string `json:"trashError"`
}

func (d *Desktop) Uninstall(ctx context.Context, q UninstallRequest) (UninstallResult, error) {
	shell, err := d.withShell()
	if err != nil {
		return UninstallResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return UninstallResult{}, err
	}
	if !q.SkipSignOut {
		signOut, cancel := context.WithTimeout(ctx, signOutTimeout)
		defer cancel()
		if err := d.remote.Forget(signOut); err != nil {
			return UninstallResult{SignOutError: err.Error()}, nil
		}
	}
	if err := d.removeIntegrations(); err != nil {
		return UninstallResult{}, err
	}
	if q.DeleteData {
		if err := d.eraseData(); err != nil {
			return UninstallResult{}, err
		}
	}
	if d.bundle != "" {
		if err := shell.MoveToTrash(d.bundle); err != nil {
			return UninstallResult{TrashError: err.Error()}, nil
		}
	}
	shell.Quit()
	return UninstallResult{}, nil
}

func (d *Desktop) removeIntegrations() error {
	var errs []error
	for _, a := range d.agents {
		state, err := d.installer.SkillState(a.Agent)
		if err == nil && (state == install.Installed || state == install.Outdated) {
			err = d.installer.RemoveSkill(a.Agent)
		}
		errs = append(errs, err)
	}
	return errors.Join(append(errs, d.installer.RemoveCLI())...)
}
