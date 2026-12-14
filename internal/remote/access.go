package remote

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

type Peer struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	User   string `json:"user"`
	UserID string `json:"userId"`
	Tagged bool   `json:"tagged,omitempty"`
}

type Self struct {
	UserID string
	Tagged bool
}

func (s Self) owner() string {
	if s.Tagged {
		return ""
	}
	return s.UserID
}

type Identify func(ctx context.Context, remoteAddr string) (Peer, error)

type Owner func(ctx context.Context) (self Self, ready bool, err error)

type DeviceStatus string

const (
	DeviceOwn     DeviceStatus = "own"
	DeviceAllowed DeviceStatus = "allowed"
	DeviceWaiting DeviceStatus = "waiting"
	DeviceBlocked DeviceStatus = "blocked"
)

type Device struct {
	Peer
	LastSeen time.Time
	Status   DeviceStatus
}

type visit struct {
	Peer
	LastSeen time.Time `json:"lastSeen"`
}

type hostSettings struct {
	Enabled bool     `json:"enabled"`
	Owner   string   `json:"owner"`
	Visits  []visit  `json:"visits"`
	Allowed []string `json:"allowed"`
	Blocked []string `json:"blocked"`
}

const (
	accessFile = "remote-host.json"
	touchEvery = time.Minute
)

func AccessFile(dataDir string) string { return filepath.Join(dataDir, accessFile) }

type Access struct {
	path string
	now  func() time.Time

	mu       sync.Mutex
	identify Identify
	ownerOf  Owner
}

func OpenAccess(path string, identify Identify) (*Access, error) {
	a := &Access{path: path, identify: identify, now: time.Now}
	if _, err := a.read(); err != nil {
		return nil, err
	}
	return a, nil
}

func Serving(path string) (bool, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("remote: %w", err)
	}
	a, err := OpenAccess(path, nil)
	if err != nil {
		return false, err
	}
	return a.Enabled()
}

func (a *Access) SetClock(now func() time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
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

func (a *Access) Enabled() (bool, error) {
	s, err := a.read()
	return s.Enabled, err
}

func (a *Access) SetEnabled(on bool) error {
	return a.update(func(s *hostSettings) error { s.Enabled = on; return nil })
}

func (a *Access) Authorize(r *http.Request) error {
	a.mu.Lock()
	identify, ownerOf, clock := a.identify, a.ownerOf, a.now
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
	var status DeviceStatus
	now := clock()
	err = a.update(func(s *hostSettings) error {
		s.Owner = self.owner()
		s.touch(peer, now)
		status = s.statusOf(peer)
		return nil
	})
	if err != nil {
		return fmt.Errorf("record %s: %w: %w", peer.Name, ErrForbidden, err)
	}
	switch status {
	case DeviceOwn, DeviceAllowed:
		return nil
	case DeviceBlocked:
		return fmt.Errorf("%w: %s is blocked on the other machine", ErrForbidden, peer.Name)
	}
	return fmt.Errorf("%w: %s waits to be allowed on the other machine (in the asx app settings, or with asx remote allow %s there)", ErrForbidden, peer.Name, peer.ID)
}

func (s *hostSettings) touch(peer Peer, now time.Time) {
	i := slices.IndexFunc(s.Visits, func(v visit) bool { return v.ID == peer.ID })
	if i < 0 {
		s.Visits = append(s.Visits, visit{Peer: peer, LastSeen: now})
		return
	}
	if s.Visits[i].Peer != peer || now.Sub(s.Visits[i].LastSeen) >= touchEvery {
		s.Visits[i] = visit{Peer: peer, LastSeen: now}
	}
}

func (s hostSettings) statusOf(p Peer) DeviceStatus {
	switch {
	case slices.Contains(s.Blocked, p.ID):
		return DeviceBlocked
	case s.Owner != "" && !p.Tagged && p.UserID == s.Owner:
		return DeviceOwn
	case slices.Contains(s.Allowed, p.ID):
		return DeviceAllowed
	}
	return DeviceWaiting
}

func (a *Access) Devices() ([]Device, error) {
	s, err := a.read()
	if err != nil {
		return []Device{}, err
	}
	out := make([]Device, 0, len(s.Visits))
	for _, v := range s.Visits {
		out = append(out, Device{Peer: v.Peer, LastSeen: v.LastSeen, Status: s.statusOf(v.Peer)})
	}
	slices.SortFunc(out, func(x, y Device) int { return cmp.Or(y.LastSeen.Compare(x.LastSeen), cmp.Compare(x.Name, y.Name)) })
	return out, nil
}

func (a *Access) Allow(id string) error {
	return a.update(func(s *hostSettings) error {
		p, ok := s.peer(id)
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownDevice, id)
		}
		switch s.statusOf(p) {
		case DeviceOwn, DeviceAllowed:
			return fmt.Errorf("%s is already allowed", p.Name)
		case DeviceBlocked:
			s.Blocked = slices.DeleteFunc(s.Blocked, func(b string) bool { return b == id })
		}
		if s.statusOf(p) == DeviceWaiting {
			s.Allowed = append(s.Allowed, id)
		}
		return nil
	})
}

func (a *Access) Block(id string) error {
	return a.update(func(s *hostSettings) error {
		p, ok := s.peer(id)
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownDevice, id)
		}
		if s.statusOf(p) == DeviceBlocked {
			return fmt.Errorf("%s is already blocked", p.Name)
		}
		s.Allowed = slices.DeleteFunc(s.Allowed, func(b string) bool { return b == id })
		s.Blocked = append(s.Blocked, id)
		return nil
	})
}

func (s hostSettings) peer(id string) (Peer, bool) {
	i := slices.IndexFunc(s.Visits, func(v visit) bool { return v.ID == id })
	if i < 0 {
		return Peer{}, false
	}
	return s.Visits[i].Peer, true
}

func (a *Access) read() (hostSettings, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var s hostSettings
	err := withFileLock(a.path, func() error {
		var err error
		s, err = loadSettings(a.path)
		return err
	})
	return s, err
}

func (a *Access) update(change func(*hostSettings) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return withFileLock(a.path, func() error {
		s, err := loadSettings(a.path)
		if err != nil {
			return err
		}
		before := s.clone()
		if err := change(&s); err != nil {
			return err
		}
		if s.equal(before) {
			return nil
		}
		return writeJSON(a.path, s)
	})
}

func (s hostSettings) clone() hostSettings {
	s.Visits, s.Allowed, s.Blocked = slices.Clone(s.Visits), slices.Clone(s.Allowed), slices.Clone(s.Blocked)
	return s
}

func (s hostSettings) equal(o hostSettings) bool {
	return s.Enabled == o.Enabled && s.Owner == o.Owner && slices.Equal(s.Allowed, o.Allowed) && slices.Equal(s.Blocked, o.Blocked) &&
		slices.EqualFunc(s.Visits, o.Visits, func(x, y visit) bool { return x.Peer == y.Peer && x.LastSeen.Equal(y.LastSeen) })
}

func loadSettings(path string) (hostSettings, error) {
	s := hostSettings{}
	if _, err := readJSON(path, &s); err != nil {
		return hostSettings{}, err
	}
	if s.Visits == nil {
		s.Visits = []visit{}
	}
	if s.Allowed == nil {
		s.Allowed = []string{}
	}
	if s.Blocked == nil {
		s.Blocked = []string{}
	}
	return s, nil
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
	Devices  []Device
}
