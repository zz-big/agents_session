package remote

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
)

type Peer struct {
	Name   string
	UserID string
	Tagged bool
}

type Self struct {
	UserID string
	Tagged bool
}

type Identify func(ctx context.Context, remoteAddr string) (Peer, error)

type Owner func(ctx context.Context) (self Self, ready bool, err error)

type hostSettings struct {
	Enabled bool `json:"enabled"`
}

const accessFile = "remote-serve.json"

func AccessFile(dataDir string) string { return filepath.Join(dataDir, accessFile) }

type Access struct {
	path string

	mu       sync.Mutex
	identify Identify
	ownerOf  Owner
}

func OpenAccess(path string) (*Access, error) {
	a := &Access{path: path}
	if _, err := a.Enabled(); err != nil {
		return nil, err
	}
	return a, nil
}

func Serving(path string) (bool, error) {
	var s hostSettings
	_, err := readJSON(path, &s)
	return s.Enabled, err
}

func (a *Access) SetIdentify(identify Identify) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.identify = identify
}

func (a *Access) SetOwner(ownerOf Owner) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ownerOf = ownerOf
}

func (a *Access) Enabled() (bool, error) { return Serving(a.path) }

func (a *Access) SetEnabled(on bool) error { return writeJSON(a.path, hostSettings{Enabled: on}) }

func (a *Access) Authorize(r *http.Request) error {
	a.mu.Lock()
	identify, ownerOf := a.identify, a.ownerOf
	a.mu.Unlock()
	if identify == nil || ownerOf == nil {
		return fmt.Errorf("no identity source: %w", ErrForbidden)
	}
	peer, err := identify(r.Context(), r.RemoteAddr)
	if err != nil {
		return fmt.Errorf("identify %s: %w: %w", r.RemoteAddr, ErrForbidden, err)
	}
	self, ready, err := ownerOf(r.Context())
	if err != nil {
		return fmt.Errorf("%w: cannot tell which account this machine is on: %w", ErrForbidden, err)
	}
	if !ready {
		return fmt.Errorf("%w: this machine is still connecting to Tailscale; try again shortly", ErrForbidden)
	}
	if self.Tagged || self.UserID == "" || peer.Tagged || peer.UserID != self.UserID {
		return fmt.Errorf("%w: %s is not signed in to the same Tailscale account as the other machine", ErrForbidden, peer.Name)
	}
	return nil
}

type HostState string

const (
	HostOff      HostState = "off"
	HostStarting HostState = "starting"
	HostLogin    HostState = "login"
	HostRunning  HostState = "running"
	HostFailed   HostState = "failed"
)

type HostStatus struct {
	State    HostState
	LoginURL string
	Stalled  bool
	Address  string
	Error    string
}
