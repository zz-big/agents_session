package app

import (
	"context"
	"errors"
	"fmt"
	"net"

	"asx/internal/remote"
)

var errNoRemote = fmt.Errorf("remote access is not part of this test: %w", errors.ErrUnsupported)

type noRemote struct{}

func WithoutRemote(_, _ string, _ remote.Source, _ *remote.Access) RemoteHost { return noRemote{} }

func (noRemote) Status(context.Context) (remote.HostStatus, error) {
	return remote.HostStatus{State: remote.HostOff}, nil
}
func (noRemote) SetEnabled(context.Context, bool) error     { return errNoRemote }
func (noRemote) Forget(context.Context) error               { return errNoRemote }
func (noRemote) Machines(context.Context) ([]string, error) { return []string{}, nil }
func (noRemote) DialContext(context.Context, string, string) (net.Conn, error) {
	return nil, errNoRemote
}
func (noRemote) Resume() error { return nil }
func (noRemote) Close() error  { return nil }
