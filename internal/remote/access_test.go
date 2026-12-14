package remote_test

import (
	"context"
	"errors"
	"net/http"

	"path/filepath"
	"testing"
	"time"

	"asx/internal/remote"
)

func peerAt(peers map[string]remote.Peer) remote.Identify {
	return func(_ context.Context, addr string) (remote.Peer, error) {
		p, ok := peers[addr]
		if !ok {
			return remote.Peer{}, errors.New("unknown address")
		}
		return p, nil
	}
}

func request(addr string) *http.Request {
	r, _ := http.NewRequest(http.MethodPost, "http://host/v1/store/Counts", nil)
	r.RemoteAddr = addr
	return r
}

var (
	laptop = remote.Peer{ID: "n1", Name: "laptop", User: "me@example.com", UserID: "u1"}
	guest  = remote.Peer{ID: "n2", Name: "guest-box", User: "friend@example.com", UserID: "u2"}
	ci     = remote.Peer{ID: "n3", Name: "ci-runner", User: "tagged-devices", UserID: "u9", Tagged: true}
	start  = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
)

const (
	fromLaptop = "100.0.0.1:1"
	fromGuest  = "100.0.0.2:1"
	fromCI     = "100.0.0.3:1"
)

func ownerIs(self remote.Self) remote.Owner {
	return func(context.Context) (remote.Self, bool, error) { return self, true, nil }
}

func openAccess(t *testing.T, path string) *remote.Access {
	t.Helper()
	a, err := remote.OpenAccess(path, peerAt(map[string]remote.Peer{fromLaptop: laptop, fromGuest: guest, fromCI: ci}))
	if err != nil {
		t.Fatal(err)
	}
	a.SetOwner(ownerIs(remote.Self{UserID: "u1"}))
	a.SetClock(func() time.Time { return start })
	return a
}

func accessIn(t *testing.T) (*remote.Access, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "remote-host.json")
	return openAccess(t, path), path
}

func statusOf(t *testing.T, a *remote.Access, id string) remote.DeviceStatus {
	t.Helper()
	devices, err := a.Devices()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range devices {
		if d.ID == id {
			return d.Status
		}
	}
	return ""
}

func allowed(t *testing.T, a *remote.Access, addr string) bool {
	t.Helper()
	err := a.Authorize(request(addr))
	if err != nil && !errors.Is(err, remote.ErrForbidden) {
		t.Fatalf("got %v, want nil or ErrForbidden", err)
	}
	return err == nil
}

func TestOwnDevicesAreAllowedAndListedWithTheirLastVisit(t *testing.T) {
	a, _ := accessIn(t)
	if !allowed(t, a, fromLaptop) {
		t.Fatal("own device refused")
	}
	devices, err := a.Devices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 || devices[0].Peer != laptop || devices[0].Status != remote.DeviceOwn || !devices[0].LastSeen.Equal(start) {
		t.Fatalf("devices %+v", devices)
	}
}

func TestOtherUsersWaitToBeAllowedAndStayAllowedAfterReopen(t *testing.T) {
	a, path := accessIn(t)
	if allowed(t, a, fromGuest) || statusOf(t, a, guest.ID) != remote.DeviceWaiting {
		t.Fatal("a device of another account was not left waiting")
	}
	if err := a.Allow(guest.ID); err != nil {
		t.Fatal(err)
	}
	if !allowed(t, openAccess(t, path), fromGuest) {
		t.Fatal("allowed device refused after reopen")
	}
}

func TestBlockingWorksOnAnyDeviceAndAllowingLetsItBackIn(t *testing.T) {
	a, _ := accessIn(t)
	allowed(t, a, fromLaptop)
	allowed(t, a, fromGuest)
	if err := a.Allow(guest.ID); err != nil {
		t.Fatal(err)
	}
	for _, p := range []remote.Peer{laptop, guest} {
		if err := a.Block(p.ID); err != nil {
			t.Fatal(err)
		}
		if statusOf(t, a, p.ID) != remote.DeviceBlocked {
			t.Fatalf("%s not blocked", p.Name)
		}
	}
	if allowed(t, a, fromLaptop) || allowed(t, a, fromGuest) {
		t.Fatal("blocked device allowed")
	}
	for _, p := range []remote.Peer{laptop, guest} {
		if err := a.Allow(p.ID); err != nil {
			t.Fatal(err)
		}
	}
	if !allowed(t, a, fromLaptop) || !allowed(t, a, fromGuest) {
		t.Fatal("device allowed again is refused")
	}
	if statusOf(t, a, laptop.ID) != remote.DeviceOwn || statusOf(t, a, guest.ID) != remote.DeviceAllowed {
		t.Fatal("devices allowed again lost their status")
	}
}

func TestUnidentifiedCallersAreRefused(t *testing.T) {
	a, _ := accessIn(t)
	if allowed(t, a, "192.0.2.1:1") {
		t.Fatal("unidentified caller allowed")
	}
}

func TestTaggedDevicesAlwaysWaitToBeAllowed(t *testing.T) {
	a, _ := accessIn(t)
	a.SetOwner(ownerIs(remote.Self{UserID: "u9"}))
	if allowed(t, a, fromCI) || statusOf(t, a, ci.ID) != remote.DeviceWaiting {
		t.Fatal("a tagged device was let in as the owner's own")
	}
}

func TestSigningTheHostIntoAnotherAccountStopsTrustingTheOldOne(t *testing.T) {
	a, _ := accessIn(t)
	if !allowed(t, a, fromLaptop) {
		t.Fatal("own device refused")
	}
	a.SetOwner(ownerIs(remote.Self{UserID: "u2"}))
	if allowed(t, a, fromLaptop) {
		t.Fatal("a device of the previous account is still trusted")
	}
	if statusOf(t, a, laptop.ID) != remote.DeviceWaiting || statusOf(t, a, guest.ID) != "" {
		t.Fatal("statuses do not follow the new account")
	}
}
