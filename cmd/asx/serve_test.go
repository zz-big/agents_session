package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"asx/internal/config"
	"asx/internal/remote"
	"asx/internal/service"
)

type scriptedServer struct {
	steps   []service.RemoteAccess
	calls   int
	enabled bool
	started bool
	stopped bool
	done    context.CancelFunc
}

func (s *scriptedServer) Start()      { s.started = true }
func (s *scriptedServer) Stop() error { s.stopped = true; return nil }
func (s *scriptedServer) SetRemoteAccess(ctx context.Context, on bool) (service.RemoteAccess, error) {
	s.enabled = on
	return s.RemoteAccess(ctx)
}
func (s *scriptedServer) RemoteAccess(context.Context) (service.RemoteAccess, error) {
	step := s.steps[min(s.calls, len(s.steps)-1)]
	s.calls++
	if s.calls >= len(s.steps)+2 {
		s.done()
	}
	return step, nil
}

func serving(t *testing.T, s *scriptedServer) dependencies {
	t.Helper()
	d := depsFor(settings(t))
	d.tick = time.Millisecond
	d.openServer = func(config.Config) (remoteServer, error) { return s, nil }
	d.interrupt = func(ctx context.Context) (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(ctx)
		s.done = cancel
		return ctx, cancel
	}
	return d
}

func TestDevicesThatQueriedThisMachineAreListedAllowedAndBlockedFromTheCommandLine(t *testing.T) {
	cfg := settings(t)
	d := depsFor(cfg)
	if out := string(successful(t, d, "remote", "devices")); !strings.Contains(out, "no device has connected") {
		t.Fatalf("devices on a fresh machine: %q", out)
	}
	host, err := remote.OpenAccess(remote.AccessFile(cfg.DataDir), func(context.Context, string) (remote.Peer, error) {
		return remote.Peer{ID: "n2", Name: "guest-box", User: "friend@example.com"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	host.SetOwner(func(context.Context) (remote.Self, bool, error) { return remote.Self{UserID: "u1"}, true, nil })
	ask := func() error {
		r, _ := http.NewRequest(http.MethodPost, "http://host/v1/store/Counts", nil)
		r.RemoteAddr = "100.0.0.2:1"
		return host.Authorize(r)
	}
	if err := ask(); !errors.Is(err, remote.ErrForbidden) {
		t.Fatalf("got %v, want ErrForbidden", err)
	}
	if out := string(successful(t, d, "remote", "devices")); !slices.Equal(deviceLine(out, "n2"), []string{"waiting", "guest-box", "friend@example.com"}) {
		t.Fatalf("devices: %q", out)
	}
	successful(t, d, "remote", "allow", "n2")
	if err := ask(); err != nil {
		t.Fatalf("allowed from the command line, still refused: %v", err)
	}
	list := decode[struct{ Devices []deviceRow }](t, successful(t, d, "remote", "devices", "--json"))
	if len(list.Devices) != 1 || list.Devices[0].Status != "allowed" || list.Devices[0].LastSeen.IsZero() {
		t.Fatalf("devices --json: %+v", list)
	}
	successful(t, d, "remote", "block", "n2")
	if err := ask(); !errors.Is(err, remote.ErrForbidden) {
		t.Fatalf("blocked from the command line, still allowed: %v", err)
	}
	if code, _, stderr := invoke(t, d, "remote", "allow", "n9"); code != 1 || !strings.Contains(stderr, "n9") || !strings.Contains(stderr, "asx remote devices") {
		t.Fatalf("allow unknown: exit=%d stderr=%s", code, stderr)
	}
}

func deviceLine(out, id string) []string {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 6 && f[5] == id {
			return f[:3]
		}
	}
	return nil
}
