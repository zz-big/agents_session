package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"text/tabwriter"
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
		return fmt.Errorf("%w; if it is the asx app, turn on remote access in its settings", err)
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
		return fmt.Errorf("%w; turn remote access off in the asx app settings, or stop asx remote serve and run this again", err)
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Stop()) }()
	if _, err := s.SetRemoteAccess(ctx, false); err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, "remote access is off; the asx app keeps it off when it starts")
	return err
}

func reportServing(w io.Writer, a service.RemoteAccess, shown map[string]bool) error {
	if a.State == string(remote.HostFailed) {
		return fmt.Errorf("remote access failed: %s", a.Error)
	}
	var lines []string
	switch {
	case a.State == string(remote.HostLogin) && a.LoginURL != "":
		lines = append(lines, "sign in to Tailscale: "+a.LoginURL)
	case a.State == string(remote.HostRunning):
		lines = append(lines, fmt.Sprintf("serving %s (read-only); Ctrl-C stops, asx remote serve off keeps it off", a.Address),
			"on another computer: asx remote add "+a.Address)
	default:
		lines = append(lines, "connecting to Tailscale…")
	}
	if a.Stalled {
		lines = append(lines, "cannot reach Tailscale yet; check the network or proxy")
	}
	for _, d := range a.Devices {
		if d.Status == string(remote.DeviceWaiting) {
			lines = append(lines, fmt.Sprintf("%s (%s) waits to be allowed: asx remote allow %s", d.Name, d.User, d.ID))
		}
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

type deviceRow struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	User     string    `json:"user"`
	Status   string    `json:"status"`
	LastSeen time.Time `json:"last_seen"`
}

func remoteDevices(w io.Writer, cfg config.Config, o options, loc *time.Location) error {
	a, err := remote.OpenAccess(remote.AccessFile(cfg.DataDir), nil)
	if err != nil {
		return err
	}
	devices, err := a.Devices()
	if err != nil {
		return err
	}
	rows := make([]deviceRow, 0, len(devices))
	for _, d := range devices {
		rows = append(rows, deviceRow{ID: d.ID, Name: d.Name, User: d.User, Status: string(d.Status), LastSeen: d.LastSeen.UTC()})
	}
	if o.json {
		return writeJSON(w, struct {
			Devices []deviceRow `json:"devices"`
		}{rows})
	}
	if len(rows) == 0 {
		_, err := fmt.Fprintln(w, "no device has connected yet")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "STATUS\tDEVICE\tACCOUNT\tLAST SEEN\tID")
	for _, r := range rows {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.Status, r.Name, r.User, r.LastSeen.In(loc).Format("2006-01-02 15:04"), r.ID)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, "asx remote allow <id> lets a device in; asx remote block <id> keeps it out")
	return err
}

func changeDevice(w io.Writer, cfg config.Config, id string, change func(*remote.Access, string) error, done string) error {
	a, err := remote.OpenAccess(remote.AccessFile(cfg.DataDir), nil)
	if err != nil {
		return err
	}
	if err := change(a, id); errors.Is(err, remote.ErrUnknownDevice) {
		return fmt.Errorf("%w; asx remote devices lists them", err)
	} else if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s %s\n", done, id)
	return err
}
