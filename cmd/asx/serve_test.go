package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"asx/internal/app"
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

func TestRemoteServePrintsTheLoginLinkTheUseCommandAndWaitingDevicesOnceEach(t *testing.T) {
	guest := service.RemoteDevice{ID: "n2", Name: "guest-box", User: "friend@example.com", Status: "waiting"}
	own := service.RemoteDevice{ID: "n1", Name: "laptop", User: "me@example.com", Status: "own"}
	s := &scriptedServer{steps: []service.RemoteAccess{
		{State: "starting"},
		{State: "login", LoginURL: "https://login.example.com/a"},
		{State: "login", LoginURL: "https://login.example.com/a"},
		{State: "running", Address: "asx-host.example.ts.net", Command: "asx remote use asx-host.example.ts.net"},
		{State: "running", Address: "asx-host.example.ts.net", Command: "asx remote use asx-host.example.ts.net", Devices: []service.RemoteDevice{guest, own}},
	}}
	out := string(successful(t, serving(t, s), "remote", "serve"))
	for _, want := range []string{"https://login.example.com/a", "asx remote use asx-host.example.ts.net", "asx remote allow n2"} {
		if strings.Count(out, want) != 1 {
			t.Errorf("%q appears %d times in:\n%s", want, strings.Count(out, want), out)
		}
	}
	if !s.enabled || !s.started || !s.stopped {
		t.Fatalf("enabled=%v started=%v stopped=%v", s.enabled, s.started, s.stopped)
	}
}

func TestRemoteServeStopsWithTheHostError(t *testing.T) {
	s := &scriptedServer{steps: []service.RemoteAccess{{State: "failed", Error: "listen: boom"}}}
	code, _, stderr := invoke(t, serving(t, s), "remote", "serve")
	if code != 1 || !strings.Contains(stderr, "listen: boom") || !s.stopped {
		t.Fatalf("exit=%d stderr=%s stopped=%v", code, stderr, s.stopped)
	}
}

func TestRemoteServeExplainsWhenTheAppAlreadyOwnsTheDataDirectory(t *testing.T) {
	d := depsFor(settings(t))
	d.openServer = func(config.Config) (remoteServer, error) { return nil, app.ErrInUse }
	if code, _, stderr := invoke(t, d, "remote", "serve"); code != 1 || !strings.Contains(stderr, "settings") {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if code, _, _ := invoke(t, d, "remote", "serve", "--json"); code != 2 {
		t.Fatalf("serve --json: exit=%d, want 2", code)
	}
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

func TestRemoteServeOffSavesTheSwitchOffWithoutStartingTheNode(t *testing.T) {
	s := &scriptedServer{steps: []service.RemoteAccess{{State: "off"}}, enabled: true}
	out := string(successful(t, serving(t, s), "remote", "serve", "off"))
	if s.enabled || s.started || !s.stopped || !strings.Contains(out, "remote access is off") {
		t.Fatalf("enabled=%v started=%v stopped=%v out=%q", s.enabled, s.started, s.stopped, out)
	}
	d := depsFor(settings(t))
	d.openServer = func(config.Config) (remoteServer, error) { return nil, app.ErrInUse }
	if code, _, stderr := invoke(t, d, "remote", "serve", "off"); code != 1 || !strings.Contains(stderr, "asx app settings") {
		t.Fatalf("serve off while in use: exit=%d stderr=%s", code, stderr)
	}
}

func TestRemoteCommandsWithoutJSONOutputRefuseTheFlag(t *testing.T) {
	d := depsFor(settings(t))
	for _, args := range [][]string{{"remote", "serve", "off", "--json"}, {"remote", "allow", "n1", "--json"}, {"remote", "block", "n1", "--json"}} {
		if code, _, stderr := invoke(t, d, args...); code != 2 || !strings.Contains(stderr, "no --json") {
			t.Fatalf("%v: exit=%d stderr=%s", args, code, stderr)
		}
	}
}

func TestRemoteAndStatusSayWhetherThisMachineIsServing(t *testing.T) {
	cfg := settings(t)
	d := depsFor(cfg)
	if out := string(successful(t, d, "remote")); strings.Contains(out, "is on") {
		t.Fatalf("remote on a fresh machine: %q", out)
	}
	access, err := remote.OpenAccess(remote.AccessFile(cfg.DataDir), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := access.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if out := string(successful(t, d, "remote")); !strings.Contains(out, "remote access to this machine is on; asx remote serve off") {
		t.Fatalf("remote while serving: %q", out)
	}
	if out := string(successful(t, d, "status")); !strings.Contains(out, "remote queries=this-machine serving=true") {
		t.Fatalf("status while serving: %q", out)
	}
}
