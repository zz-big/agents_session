package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"asx/internal/remote"
)

type fakeHost struct {
	status    remote.HostStatus
	enabled   []bool
	fail      error
	statusErr error
	machines  []string
}

func (h *fakeHost) Status(context.Context) (remote.HostStatus, error) {
	return h.status, h.statusErr
}
func (h *fakeHost) SetEnabled(_ context.Context, on bool) error {
	h.enabled = append(h.enabled, on)
	return h.fail
}
func (h *fakeHost) Forget(context.Context) error               { return h.fail }
func (h *fakeHost) Allow(string) error                         { return h.fail }
func (h *fakeHost) Block(string) error                         { return h.fail }
func (h *fakeHost) Machines(context.Context) ([]string, error) { return h.machines, h.fail }

func TestRemoteAccessOffersTheCommandOnlyOnceTheHostHasAnAddress(t *testing.T) {
	h := &fakeHost{status: remote.HostStatus{State: remote.HostLogin, LoginURL: "https://login.example.com/a"}}
	d := NewDesktop(nil, nil, nil, nil, nil, nil, h, nil)
	got, err := d.RemoteAccess(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Command != "" || got.LoginURL == "" || got.State != "login" {
		t.Fatalf("got %+v, want a login link and no command", got)
	}
	h.status = remote.HostStatus{State: remote.HostLogin, Stalled: true}
	if got, err = d.RemoteAccess(context.Background()); err != nil || !got.Stalled {
		t.Fatalf("got %+v, %v; want the stall passed through", got, err)
	}
	h.status = remote.HostStatus{State: remote.HostRunning, Address: "asx-mac.example.ts.net",
		Devices: []remote.Device{{Peer: remote.Peer{ID: "n2", Name: "guest", User: "friend@example.com"}, Status: remote.DeviceWaiting, LastSeen: time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600))}}}
	got, err = d.RemoteAccess(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []RemoteDevice{{ID: "n2", Name: "guest", User: "friend@example.com", LastSeen: "2026-01-02T02:04:05Z", Status: "waiting"}}
	if got.Command != "asx remote add asx-mac.example.ts.net" || !slices.Equal(got.Devices, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestRemoteAccessChangesReportHostErrors(t *testing.T) {
	h := &fakeHost{fail: errors.New("boom")}
	d := NewDesktop(nil, nil, nil, nil, nil, nil, h, nil)
	if _, err := d.SetRemoteAccess(context.Background(), true); err == nil {
		t.Fatal("want the host error")
	}
	if len(h.enabled) != 1 || !h.enabled[0] {
		t.Fatalf("enabled calls %v", h.enabled)
	}
}

func TestOpenRemoteLoginOpensOnlyTheWaitingHTTPSLink(t *testing.T) {
	h := &fakeHost{status: remote.HostStatus{State: remote.HostRunning}}
	d := NewDesktop(nil, nil, nil, nil, nil, nil, h, nil)
	var opened []string
	open := func(url string) error { opened = append(opened, url); return nil }
	if err := OpenRemoteLogin(context.Background(), d, open); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("got %v, want ErrUnsupported while no login waits", err)
	}
	h.status = remote.HostStatus{State: remote.HostLogin, LoginURL: "javascript:alert(1)"}
	if err := OpenRemoteLogin(context.Background(), d, open); err == nil {
		t.Fatal("opened a non-https link")
	}
	h.status = remote.HostStatus{State: remote.HostLogin, LoginURL: "https://login.example.com/a"}
	if err := OpenRemoteLogin(context.Background(), d, open); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 1 || opened[0] != "https://login.example.com/a" {
		t.Fatalf("opened %v", opened)
	}
}

func TestRemoteAccessReportsAHostThatCannotTellItsStatusAsAnError(t *testing.T) {
	h := &fakeHost{statusErr: errors.New("remote: decode remote-host.json: boom")}
	d := NewDesktop(nil, nil, nil, nil, nil, nil, h, nil)
	if _, err := d.RemoteAccess(context.Background()); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("got %v, want the status error", err)
	}
}
