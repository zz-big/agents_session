package main

import (
	"context"
	"errors"

	"asx/internal/app"
	"asx/internal/remote"
	"asx/internal/store"
)

type noRemote struct{}

func withoutRemote(string, string, store.Reader, *remote.Access) app.RemoteHost { return noRemote{} }

func (noRemote) Status(context.Context) (remote.HostStatus, error) {
	return remote.HostStatus{State: remote.HostOff}, nil
}
func (noRemote) SetEnabled(context.Context, bool) error { return errors.ErrUnsupported }
func (noRemote) Forget(context.Context) error           { return errors.ErrUnsupported }
func (noRemote) Allow(string) error                     { return errors.ErrUnsupported }
func (noRemote) Block(string) error                     { return errors.ErrUnsupported }
func (noRemote) Resume() error                          { return nil }
func (noRemote) Close() error                           { return nil }
