package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"asx/internal/remote"
)

type RemoteHost interface {
	Status(ctx context.Context) (remote.HostStatus, error)
	SetEnabled(ctx context.Context, on bool) error
	Forget(ctx context.Context) error
	Allow(id string) error
	Block(id string) error
	Machines(ctx context.Context) ([]string, error)
}

type RemoteAccess struct {
	State    string         `json:"state"`
	LoginURL string         `json:"loginUrl"`
	Stalled  bool           `json:"stalled"`
	Address  string         `json:"address"`
	Command  string         `json:"command"`
	Error    string         `json:"error"`
	Devices  []RemoteDevice `json:"devices"`
}

type RemoteDevice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	User     string `json:"user"`
	LastSeen string `json:"lastSeen"`
	Status   string `json:"status"`
}

func (d *Desktop) RemoteAccess(ctx context.Context) (RemoteAccess, error) {
	if err := ctx.Err(); err != nil {
		return RemoteAccess{}, err
	}
	st, err := d.remote.Status(ctx)
	if err != nil {
		return RemoteAccess{}, err
	}
	out := RemoteAccess{State: string(st.State), LoginURL: st.LoginURL, Stalled: st.Stalled, Address: st.Address, Error: st.Error,
		Devices: devices(st.Devices)}
	if st.Address != "" {
		out.Command = "asx remote add " + st.Address
	}
	return out, nil
}

func (d *Desktop) SetRemoteAccess(ctx context.Context, on bool) (RemoteAccess, error) {
	return d.remoteChange(ctx, func() error { return d.remote.SetEnabled(ctx, on) })
}

func (d *Desktop) ForgetRemoteAccess(ctx context.Context) (RemoteAccess, error) {
	return d.remoteChange(ctx, func() error { return d.remote.Forget(ctx) })
}

func (d *Desktop) AllowDevice(ctx context.Context, id string) (RemoteAccess, error) {
	return d.remoteChange(ctx, func() error { return d.remote.Allow(id) })
}

func (d *Desktop) BlockDevice(ctx context.Context, id string) (RemoteAccess, error) {
	return d.remoteChange(ctx, func() error { return d.remote.Block(id) })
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

func devices(ds []remote.Device) []RemoteDevice {
	out := make([]RemoteDevice, 0, len(ds))
	for _, d := range ds {
		out = append(out, RemoteDevice{ID: d.ID, Name: d.Name, User: d.User, LastSeen: d.LastSeen.UTC().Format(time.RFC3339), Status: string(d.Status)})
	}
	return out
}

func OpenRemoteLogin(ctx context.Context, d *Desktop, open func(url string) error) error {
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
	return open(st.LoginURL)
}
