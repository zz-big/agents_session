package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"asx/internal/app"
	"asx/internal/app/tailnethost"
	"asx/internal/config"
	"asx/internal/remote"
	"asx/internal/service"
)

type remoteServer interface {
	Start()
	Stop() error
	RemoteAccess(context.Context) (service.RemoteAccess, error)
	SetRemoteAccess(context.Context, bool) (service.RemoteAccess, error)
}

type coreServer struct{ *app.Core }

func (c coreServer) RemoteAccess(ctx context.Context) (service.RemoteAccess, error) {
	return c.Desktop.RemoteAccess(ctx)
}

func (c coreServer) SetRemoteAccess(ctx context.Context, on bool) (service.RemoteAccess, error) {
	return c.Desktop.SetRemoteAccess(ctx, on)
}

func openTailnetServer(cfg config.Config) (remoteServer, error) {
	core, err := app.New(cfg, tailnethost.New, nil)
	if err != nil {
		return nil, err
	}
	return coreServer{core}, nil
}

func serveRemote(ctx context.Context, w io.Writer, cfg config.Config, d dependencies) (err error) {
	s, err := d.openServer(cfg)
	if errors.Is(err, app.ErrInUse) {
		return fmt.Errorf("%w; if it is the %s app, turn on remote access in its settings", err, program)
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Stop()) }()
	s.Start()
	serving, stop := d.interrupt(ctx)
	defer stop()
	access, err := s.SetRemoteAccess(serving, true)
	shown := map[string]bool{}
	for {
		if serving.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		if err := reportServing(w, access, shown); err != nil {
			return err
		}
		select {
		case <-serving.Done():
			return ctx.Err()
		case <-time.After(d.tick):
		}
		access, err = s.RemoteAccess(serving)
	}
}

func serveOff(ctx context.Context, w io.Writer, cfg config.Config, d dependencies) (err error) {
	s, err := d.openServer(cfg)
	if errors.Is(err, app.ErrInUse) {
		return fmt.Errorf("%[1]w; turn remote access off in the %[2]s app settings, or stop %[2]s remote serve and run this again", err, program)
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Stop()) }()
	if _, err := s.SetRemoteAccess(ctx, false); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "remote access is off; the %s app keeps it off when it starts\n", program)
	return err
}

func reportServing(w io.Writer, a service.RemoteAccess, shown map[string]bool) error {
	if a.State == remote.HostFailed {
		return fmt.Errorf("remote access failed: %s", a.Error)
	}
	var lines []string
	switch {
	case a.State == remote.HostLogin && a.LoginURL != "":
		lines = append(lines, "sign in to Tailscale: "+a.LoginURL)
	case a.State == remote.HostRunning:
		lines = append(lines, fmt.Sprintf("serving %s (read-only); Ctrl-C stops, %s remote serve off keeps it off", a.Address, program),
			"on another computer: asx remote add "+a.Address)
	default:
		lines = append(lines, "connecting to Tailscale…")
	}
	if a.Stalled {
		lines = append(lines, "cannot reach Tailscale yet; check the network or proxy")
	}
	for _, line := range lines {
		if shown[line] {
			continue
		}
		shown[line] = true
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return flushOf(w)()
}
