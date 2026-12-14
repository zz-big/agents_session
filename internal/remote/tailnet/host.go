package tailnet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"tailscale.com/envknob"
	"tailscale.com/logtail"
	"tailscale.com/net/netns"
	"tailscale.com/types/logger"

	"asx/internal/remote"
)

type node interface {
	listen() (net.Listener, error)
	backend(ctx context.Context) (state, authURL, dnsName string, err error)
	self(ctx context.Context) (remote.Self, bool, error)
	whois(ctx context.Context, addr string) (remote.Peer, error)
	peers(ctx context.Context) ([]peer, error)
	dial(ctx context.Context, network, addr string) (net.Conn, error)
	logout(ctx context.Context) error
	close() error
}

type connectFunc func(dir, name string) (node, error)

var ErrBusy = errors.New("remote access is already changing; try again")

type Host struct {
	dir     string
	name    string
	source  remote.Source
	access  *remote.Access
	connect connectFunc
	now     func() time.Time
	poll    time.Duration

	op sync.Mutex

	mu      sync.Mutex
	run     *running
	failure error
	phase   phase
}

type running struct {
	node node
	web  *http.Server
}

func New(dir, hostname string, source remote.Source, access *remote.Access) *Host {
	quiet()
	return newHost(dir, hostname, source, access, connectTailnet)
}

func newHost(dir, hostname string, source remote.Source, access *remote.Access, connect connectFunc) *Host {
	return &Host{dir: dir, name: NodeName(hostname), source: source, access: access, connect: connect, now: time.Now, poll: 200 * time.Millisecond}
}

var quietOnce sync.Once

func quiet() {
	quietOnce.Do(func() {
		envknob.SetNoLogsNoSupport()
		logtail.Disable()
		netns.SetDisableBindConnToInterface(logger.Discard, true)
		log.SetOutput(withoutRoutineProxyLines{log.Writer()})
	})
}

var routineProxyLines = []string{"tshttpproxy: using proxy ", "tshttpproxy: CONNECT response "}

type withoutRoutineProxyLines struct{ w io.Writer }

func (f withoutRoutineProxyLines) Write(p []byte) (int, error) {
	for _, line := range routineProxyLines {
		if bytes.Contains(p, []byte(line)) {
			return len(p), nil
		}
	}
	return f.w.Write(p)
}

func NodeName(hostname string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSuffix(hostname, ".local")) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	name := strings.Trim(b.String(), "-")
	if name == "" {
		return "asx"
	}
	return "asx-" + name
}

func (h *Host) Resume() error {
	h.op.Lock()
	defer h.op.Unlock()
	on, err := h.access.Enabled()
	if err != nil || !on {
		return err
	}
	return h.start()
}

func (h *Host) SetEnabled(ctx context.Context, on bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !h.op.TryLock() {
		return ErrBusy
	}
	defer h.op.Unlock()
	if err := h.access.SetEnabled(on); err != nil {
		return err
	}
	if on {
		return h.start()
	}
	return h.stop()
}

func (h *Host) start() (err error) {
	h.mu.Lock()
	if h.run != nil {
		h.mu.Unlock()
		return nil
	}
	h.failure = nil
	h.mu.Unlock()
	defer func() {
		if err != nil {
			h.mu.Lock()
			h.failure = err
			h.mu.Unlock()
		}
	}()
	n, err := h.connect(h.dir, h.name)
	if err != nil {
		return fmt.Errorf("remote: start: %w", err)
	}
	ln, err := n.listen()
	if err != nil {
		return errors.Join(fmt.Errorf("remote: listen: %w", err), n.close())
	}
	h.access.SetIdentify(n.whois)
	h.access.SetOwner(n.self)
	r := &running{node: n, web: &http.Server{Handler: remote.Handler(h.source, h.access.Authorize, replyFailed), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}}
	h.mu.Lock()
	h.run, h.phase = r, phase{since: h.now()}
	h.mu.Unlock()
	go h.serve(r, ln)
	return nil
}

func (h *Host) serve(r *running, ln net.Listener) {
	err := r.web.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return
	}
	failure := errors.Join(fmt.Errorf("remote: serve: %w", err), r.node.close())
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.run == r {
		h.run, h.failure = nil, failure
	}
}

func replyFailed(err error) { fmt.Fprintln(os.Stderr, "remote access: reply:", err) }

func (h *Host) stop() error {
	h.mu.Lock()
	r := h.run
	h.run, h.failure = nil, nil
	h.mu.Unlock()
	if r == nil {
		return nil
	}
	ctx, release := context.WithTimeout(context.Background(), 5*time.Second)
	defer release()
	return errors.Join(r.web.Shutdown(ctx), r.node.close())
}

func (h *Host) Close() error {
	h.op.Lock()
	defer h.op.Unlock()
	return h.stop()
}

func (h *Host) Forget(ctx context.Context) error {
	if !h.op.TryLock() {
		return ErrBusy
	}
	defer h.op.Unlock()
	if err := h.logout(ctx); err != nil {
		return err
	}
	if err := h.access.SetEnabled(false); err != nil {
		return err
	}
	if err := h.stop(); err != nil {
		return err
	}
	if err := os.RemoveAll(h.dir); err != nil {
		return fmt.Errorf("remote: remove %s: %w", filepath.Base(h.dir), err)
	}
	return nil
}

func (h *Host) logout(ctx context.Context) error {
	h.mu.Lock()
	r := h.run
	h.mu.Unlock()
	if r != nil {
		return wrapLogout(r.node.logout(ctx))
	}
	if _, err := os.Stat(h.dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("remote: %w", err)
	}
	n, err := h.connect(h.dir, h.name)
	if err != nil {
		return fmt.Errorf("remote: cannot start the node to sign it out: %w; remove this machine at %s instead", err, adminMachines)
	}
	return errors.Join(wrapLogout(n.logout(ctx)), n.close())
}

const adminMachines = "https://login.tailscale.com/admin/machines"

func wrapLogout(err error) error {
	if err != nil {
		return fmt.Errorf("remote: sign out: %w", err)
	}
	return nil
}

func (h *Host) Status(ctx context.Context) (remote.HostStatus, error) {
	devices, err := h.access.Devices()
	if err != nil {
		return remote.HostStatus{}, err
	}
	out := remote.HostStatus{State: remote.HostOff, Devices: devices}
	h.mu.Lock()
	r, failure := h.run, h.failure
	h.mu.Unlock()
	if failure != nil {
		out.State, out.Error = remote.HostFailed, failure.Error()
		return out, nil
	}
	if r == nil {
		return out, nil
	}
	backend, authURL, dnsName, err := r.node.backend(ctx)
	if err != nil {
		out.State, out.Error = remote.HostFailed, err.Error()
		return out, nil
	}
	out.State, out.LoginURL, out.Address = stateOf(backend, authURL, dnsName)
	now := h.now()
	h.mu.Lock()
	since := h.phase.observe(out, now)
	h.mu.Unlock()
	out.Stalled = stalled(out, since, now)
	return out, nil
}

func stateOf(backend, authURL, dnsName string) (state remote.HostState, loginURL, address string) {
	switch backend {
	case "Running":
		return remote.HostRunning, "", strings.TrimSuffix(dnsName, ".")
	case "NeedsLogin", "NeedsMachineAuth":
		return remote.HostLogin, authURL, ""
	}
	return remote.HostStarting, "", ""
}

const stallAfter = 20 * time.Second

type phase struct {
	key   string
	since time.Time
}

func (p *phase) observe(st remote.HostStatus, now time.Time) time.Time {
	key := fmt.Sprintf("%s/%t", st.State, st.LoginURL != "")
	if p.key != "" && key != p.key {
		p.since = now
	}
	p.key = key
	return p.since
}

func stalled(st remote.HostStatus, since, now time.Time) bool {
	waiting := st.State == remote.HostStarting || st.State == remote.HostLogin && st.LoginURL == ""
	return waiting && now.Sub(since) >= stallAfter
}

func (h *Host) Machines(ctx context.Context) ([]string, error) {
	h.mu.Lock()
	r := h.run
	h.mu.Unlock()
	if r == nil {
		return []string{}, nil
	}
	peers, err := r.node.peers(ctx)
	if err != nil {
		return nil, fmt.Errorf("remote: list machines: %w", err)
	}
	out := []string{}
	for _, p := range peers {
		asx := p.hostname == "asx" || strings.HasPrefix(p.hostname, "asx-")
		if asx && p.online && p.mine && p.hostname != h.name && p.name != "" {
			out = append(out, p.name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

var systemDialer = &net.Dialer{Timeout: remote.ConnectTimeout}

type peer struct {
	name, hostname string
	online, mine   bool
}

func (h *Host) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	h.mu.Lock()
	r := h.run
	h.mu.Unlock()
	if r == nil {
		return systemDialer.DialContext(ctx, network, addr)
	}
	for {
		state, authURL, _, err := r.node.backend(ctx)
		switch {
		case err != nil:
			return nil, fmt.Errorf("remote: node state: %w", err)
		case state == "Running":
			ctx, cancel := context.WithTimeout(ctx, remote.ConnectTimeout)
			defer cancel()
			return r.node.dial(ctx, network, addr)
		case state == "NeedsLogin" && authURL != "":
			return systemDialer.DialContext(ctx, network, addr)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(h.poll):
		}
	}
}

func (h *Host) Allow(id string) error { return h.access.Allow(id) }

func (h *Host) Block(id string) error { return h.access.Block(id) }
