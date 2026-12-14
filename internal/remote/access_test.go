package remote_test

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"asx/internal/remote"
)

func request(addr string) *http.Request {
	r, _ := http.NewRequest(http.MethodPost, "http://host/v1/store/Counts", nil)
	r.RemoteAddr = addr
	return r
}

var (
	laptop = remote.Peer{Name: "laptop", UserID: "u1"}
	guest  = remote.Peer{Name: "guest-box", UserID: "u2"}
	ci     = remote.Peer{Name: "ci-runner", UserID: "u9", Tagged: true}
)

const (
	fromLaptop = "100.0.0.1:1"
	fromGuest  = "100.0.0.2:1"
	fromCI     = "100.0.0.3:1"
)

func accessOwnedBy(t *testing.T, self remote.Self) *remote.Access {
	t.Helper()
	a, err := remote.OpenAccess(filepath.Join(t.TempDir(), "remote-serve.json"))
	if err != nil {
		t.Fatal(err)
	}
	peers := map[string]remote.Peer{fromLaptop: laptop, fromGuest: guest, fromCI: ci}
	a.SetIdentify(func(_ context.Context, addr string) (remote.Peer, error) {
		p, ok := peers[addr]
		if !ok {
			return remote.Peer{}, errors.New("unknown address")
		}
		return p, nil
	})
	a.SetOwner(func(context.Context) (remote.Self, bool, error) { return self, true, nil })
	return a
}

func allowed(t *testing.T, a *remote.Access, addr string) bool {
	t.Helper()
	err := a.Authorize(request(addr))
	if err != nil && !errors.Is(err, remote.ErrForbidden) {
		t.Fatalf("got %v, want nil or ErrForbidden", err)
	}
	return err == nil
}

func TestOnlyUntaggedDevicesOfTheHostsOwnTailscaleUserAreAllowed(t *testing.T) {
	a := accessOwnedBy(t, remote.Self{UserID: "u1"})
	if !allowed(t, a, fromLaptop) {
		t.Fatal("own device refused")
	}
	for _, addr := range []string{fromGuest, fromCI, "192.0.2.1:1"} {
		if allowed(t, a, addr) {
			t.Fatalf("caller at %s allowed", addr)
		}
	}
	if allowed(t, accessOwnedBy(t, remote.Self{UserID: "u9"}), fromCI) {
		t.Fatal("a tagged device was let in as the owner's own")
	}
	if allowed(t, accessOwnedBy(t, remote.Self{UserID: "u1", Tagged: true}), fromLaptop) {
		t.Fatal("a tagged host trusted a user's device")
	}
	if allowed(t, accessOwnedBy(t, remote.Self{UserID: "u2"}), fromLaptop) {
		t.Fatal("a device of another account is trusted")
	}
}
