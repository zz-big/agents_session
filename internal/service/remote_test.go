package service

import (
	"context"
	"errors"

	"testing"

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

func TestOpenRemoteLoginOpensOnlyTheWaitingHTTPSLink(t *testing.T) {
	h := &fakeHost{status: remote.HostStatus{State: remote.HostRunning}}
	shell := &fakeShell{}
	d := NewDesktop(DesktopDeps{Remote: h, Shell: shell})
	if err := d.OpenRemoteLogin(context.Background()); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("got %v, want ErrUnsupported while no login waits", err)
	}
	h.status = remote.HostStatus{State: remote.HostLogin, LoginURL: "javascript:alert(1)"}
	if err := d.OpenRemoteLogin(context.Background()); err == nil {
		t.Fatal("opened a non-https link")
	}
	h.status = remote.HostStatus{State: remote.HostLogin, LoginURL: "https://login.example.com/a"}
	if err := d.OpenRemoteLogin(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(shell.acted) != 1 || shell.acted[0] != "https://login.example.com/a" {
		t.Fatalf("opened %v", shell.acted)
	}
}
