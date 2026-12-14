package main

import (
	"context"
	"errors"
	"net"

	"asx/internal/app"
	"asx/internal/remote"
)

type noRemote struct{}

func withoutRemote(string, string, remote.Source, *remote.Access) app.RemoteHost { return noRemote{} }

func (noRemote) Status(context.Context) (remote.HostStatus, error) {
	return remote.HostStatus{State: remote.HostOff}, nil
}
func (noRemote) SetEnabled(context.Context, bool) error     { return errors.ErrUnsupported }
func (noRemote) Forget(context.Context) error               { return errors.ErrUnsupported }
func (noRemote) Allow(string) error                         { return errors.ErrUnsupported }
func (noRemote) Block(string) error                         { return errors.ErrUnsupported }
func (noRemote) Machines(context.Context) ([]string, error) { return []string{}, nil }
func (noRemote) DialContext(context.Context, string, string) (net.Conn, error) {
	return nil, errors.ErrUnsupported
}
func (noRemote) Resume() error { return nil }
func (noRemote) Close() error  { return nil }
