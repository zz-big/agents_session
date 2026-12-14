package app

import (
	"context"
	"errors"
	"fmt"
	"net"

	"asx/internal/remote"
)

var errNoRemote = fmt.Errorf("remote access is not part of this test: %w", errors.ErrUnsupported)

type noRemote struct{ access *remote.Access }

func WithoutRemote(_, _ string, _ remote.Source, access *remote.Access) RemoteHost {
	return noRemote{access: access}
}

func (n noRemote) Status(context.Context) (remote.HostStatus, error) {
	d, err := n.access.Devices()
	return remote.HostStatus{State: remote.HostOff, Devices: d}, err
}
func (noRemote) SetEnabled(context.Context, bool) error     { return errNoRemote }
func (noRemote) Forget(context.Context) error               { return errNoRemote }
func (noRemote) Allow(string) error                         { return errNoRemote }
func (noRemote) Block(string) error                         { return errNoRemote }
func (noRemote) Machines(context.Context) ([]string, error) { return []string{}, nil }
func (noRemote) DialContext(context.Context, string, string) (net.Conn, error) {
	return nil, errNoRemote
}
func (noRemote) Resume() error { return nil }
func (noRemote) Close() error  { return nil }
