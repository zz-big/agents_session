package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"asx/internal/remote"
)

type RemoteHost interface {
	Status(ctx context.Context) (remote.HostStatus, error)
	SetEnabled(ctx context.Context, on bool) error
	Forget(ctx context.Context) error
	Machines(ctx context.Context) ([]string, error)
}

type RemoteAccess struct {
	State    remote.HostState `json:"state"`
	LoginURL string           `json:"loginUrl"`
	Stalled  bool             `json:"stalled"`
	Address  string           `json:"address"`
	Error    string           `json:"error"`
}

func (d *Desktop) RemoteAccess(ctx context.Context) (RemoteAccess, error) {
	if err := ctx.Err(); err != nil {
		return RemoteAccess{}, err
	}
	st, err := d.remote.Status(ctx)
	if err != nil {
		return RemoteAccess{}, err
	}
	return RemoteAccess{State: st.State, LoginURL: st.LoginURL, Stalled: st.Stalled, Address: st.Address, Error: st.Error}, nil
}

func (d *Desktop) SetRemoteAccess(ctx context.Context, on bool) (RemoteAccess, error) {
	return d.remoteChange(ctx, func() error { return d.remote.SetEnabled(ctx, on) })
}

func (d *Desktop) ForgetRemoteAccess(ctx context.Context) (RemoteAccess, error) {
	return d.remoteChange(ctx, func() error { return d.remote.Forget(ctx) })
}

func (d *Desktop) remoteChange(ctx context.Context, apply func() error) (RemoteAccess, error) {
	if err := ctx.Err(); err != nil {
		return RemoteAccess{}, err
	}
	if err := apply(); err != nil {
		return RemoteAccess{}, err
	}
	return d.RemoteAccess(ctx)
}

func (d *Desktop) OpenRemoteLogin(ctx context.Context) error {
	shell, err := d.withShell()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	st, err := d.remote.Status(ctx)
	if err != nil {
		return err
	}
	if st.State != remote.HostLogin || !strings.HasPrefix(st.LoginURL, "https://") {
		return fmt.Errorf("remote access: no login is waiting: %w", errors.ErrUnsupported)
	}
	return shell.OpenURL(st.LoginURL)
}
