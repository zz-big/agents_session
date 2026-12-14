package tailnet

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"asx/internal/remote"
	"asx/internal/testkit"
)

type fakeListener struct {
	fail   chan error
	closed chan struct{}
	once   sync.Once
}

func newFakeListener() *fakeListener {
	return &fakeListener{fail: make(chan error, 1), closed: make(chan struct{})}
}

func (l *fakeListener) Accept() (net.Conn, error) {
	select {
	case err := <-l.fail:
		return nil, err
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *fakeListener) Close() error   { l.once.Do(func() { close(l.closed) }); return nil }
func (l *fakeListener) Addr() net.Addr { return &net.TCPAddr{} }

type fakeNode struct {
	ln        *fakeListener
	closed    bool
	loggedOut bool
	peerList  []peer
	state     string
	authURL   string
	states    []string
}

func (n *fakeNode) listen() (net.Listener, error) { return n.ln, nil }
func (n *fakeNode) backend(context.Context) (string, string, string, error) {
	if len(n.states) > 0 {
		state := n.states[0]
		n.states = n.states[1:]
		return state, "", "", nil
	}
	if n.state != "" {
		return n.state, n.authURL, "", nil
	}
	return "Running", "", "asx-box.example.ts.net.", nil
}
func (n *fakeNode) self(context.Context) (remote.Self, bool, error) {
	return remote.Self{UserID: "u1"}, true, nil
}
func (n *fakeNode) whois(context.Context, string) (remote.Peer, error) {
	return remote.Peer{}, errors.New("no peers")
}
func (n *fakeNode) peers(context.Context) ([]peer, error) { return n.peerList, nil }
func (n *fakeNode) dial(context.Context, string, string) (net.Conn, error) {
	return nil, errors.New("dialed through the node")
}
func (n *fakeNode) logout(context.Context) error { n.loggedOut = true; return nil }
func (n *fakeNode) close() error                 { n.closed = true; return nil }

type fakeTailnet struct {
	gate  *testkit.Gate
	fail  error
	peers []peer
	mu    sync.Mutex
	nodes []*fakeNode
}

func (f *fakeTailnet) connect(string, string) (node, error) {
	if err := f.gate.Wait(context.Background()); err != nil {
		return nil, err
	}
	if f.fail != nil {
		return nil, f.fail
	}
	n := &fakeNode{ln: newFakeListener(), peerList: f.peers}
	f.mu.Lock()
	f.nodes = append(f.nodes, n)
	f.mu.Unlock()
	return n, nil
}

func (f *fakeTailnet) last() *fakeNode {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.nodes[len(f.nodes)-1]
}

func fakeHost(t *testing.T) (*Host, *fakeTailnet) {
	t.Helper()
	data := t.TempDir()
	access, err := remote.OpenAccess(remote.AccessFile(data), nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeTailnet{gate: testkit.NewGate()}
	h := newHost(filepath.Join(data, "tailscale"), "box", remote.Source{Reader: testkit.TempStore(t), Projects: func() []string { return nil }}, access, f.connect)
	t.Cleanup(func() {
		if err := h.Close(); err != nil {
			t.Error(err)
		}
	})
	return h, f
}

func until(t *testing.T, done func() bool) {
	t.Helper()
	deadline, _ := t.Deadline()
	for !done() {
		if !deadline.IsZero() && time.Now().After(deadline) {
			t.Fatal("condition never held")
		}
		runtime.Gosched()
	}
}

func TestChangesWhileRemoteAccessIsStillChangingAreRefused(t *testing.T) {
	h, f := fakeHost(t)
	ctx := context.Background()
	f.gate.Close()
	turnedOn := make(chan error, 1)
	go func() { turnedOn <- h.SetEnabled(ctx, true) }()
	f.gate.AwaitArrival(t, 10*time.Second)
	if err := h.SetEnabled(ctx, false); !errors.Is(err, ErrBusy) {
		t.Fatalf("turning off while turning on: %v, want ErrBusy", err)
	}
	if err := h.Forget(ctx); !errors.Is(err, ErrBusy) {
		t.Fatalf("signing out while turning on: %v, want ErrBusy", err)
	}
	f.gate.Open()
	if err := testkit.Recv(t, turnedOn, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	on, err := h.access.Enabled()
	if err != nil {
		t.Fatal(err)
	}
	if st := mustStatus(t, h); !on || st.State != remote.HostRunning {
		t.Fatalf("enabled=%v state=%s; the saved switch and the node disagree", on, st.State)
	}
}

func TestAServingFailureShowsAndTurningOnAgainRecovers(t *testing.T) {
	h, f := fakeHost(t)
	ctx := context.Background()
	if err := h.SetEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	first := f.last()
	first.ln.fail <- errors.New("listener broke")
	until(t, func() bool { return mustStatus(t, h).State == remote.HostFailed })
	if st := mustStatus(t, h); !strings.Contains(st.Error, "listener broke") || !first.closed {
		t.Fatalf("status %+v, node closed=%v", st, first.closed)
	}
	if err := h.SetEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	if st := mustStatus(t, h); st.State != remote.HostRunning || f.last() == first {
		t.Fatalf("after turning on again: %s, new node=%v", st.State, f.last() != first)
	}
}

func TestSigningOutWhileStoppedStillSignsTheNodeOut(t *testing.T) {
	h, f := fakeHost(t)
	if err := os.MkdirAll(h.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := h.Forget(context.Background()); err != nil {
		t.Fatal(err)
	}
	n := f.last()
	if !n.loggedOut || !n.closed {
		t.Fatalf("logged out=%v closed=%v", n.loggedOut, n.closed)
	}
	if _, err := os.Stat(h.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("node state left behind: %v", err)
	}
}

func TestANodeThatCannotStartToSignOutIsKeptAndTheAdminPageNamed(t *testing.T) {
	h, f := fakeHost(t)
	if err := os.MkdirAll(h.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f.fail = errors.New("state damaged")
	err := h.Forget(context.Background())
	if err == nil || !strings.Contains(err.Error(), adminMachines) {
		t.Fatalf("got %v, want the admin page named", err)
	}
	if _, err := os.Stat(h.dir); err != nil {
		t.Fatalf("node state removed although it was not signed out: %v", err)
	}
}

func TestSigningOutWithoutANodeTouchesNothingElse(t *testing.T) {
	h, f := fakeHost(t)
	if err := h.Forget(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.nodes) != 0 {
		t.Fatal("started a node only to sign it out although none existed")
	}
}

func mustStatus(t *testing.T, h *Host) remote.HostStatus {
	t.Helper()
	st, err := h.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestMachinesListsOnlyMyOnlineAsxPeersByTheirTailnetNameAndNeverThisMachine(t *testing.T) {
	h, f := fakeHost(t)
	ctx := context.Background()
	if got, err := h.Machines(ctx); err != nil || len(got) != 0 {
		t.Fatalf("while off: %v, %v", got, err)
	}
	f.peers = []peer{
		{name: "asx-studio", hostname: "asx-studio", online: true, mine: true},
		{name: "asx-imac-1", hostname: "asx-imac", online: true, mine: true},
		{name: "asx-box-1", hostname: "asx-box", online: true, mine: true},
		{name: "asx-old", hostname: "asx-old", online: false, mine: true},
		{name: "asx-guest", hostname: "asx-guest", online: true, mine: false},
		{name: "phone", hostname: "phone", online: true, mine: true},
		{name: "asx-box-2", hostname: "asx-box", online: true, mine: true},
	}
	h.name = "asx-box"
	if err := h.SetEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	got, err := h.Machines(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"asx-imac-1", "asx-studio"}; !slices.Equal(got, want) {
		t.Fatalf("machines %v, want %v", got, want)
	}
}

func TestDialingWaitsUntilTheNodeRunsAndUsesTheSystemNetworkOnlyWithoutOneOrWhileItWaitsForSignIn(t *testing.T) {
	h, f := fakeHost(t)
	ctx := context.Background()
	closed := "127.0.0.1:1"
	if _, err := h.DialContext(ctx, "tcp", closed); err == nil || err.Error() == "dialed through the node" {
		t.Fatalf("without a node: %v", err)
	}
	if err := h.SetEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	h.poll = time.Millisecond
	f.last().states = []string{"NoState", "Starting", "NeedsLogin"}
	if _, err := h.DialContext(ctx, "tcp", closed); err == nil || err.Error() != "dialed through the node" || len(f.last().states) != 0 {
		t.Fatalf("after starting: %v, %d states left", err, len(f.last().states))
	}
	f.last().state = "Starting"
	waiting, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := h.DialContext(waiting, "tcp", closed); !errors.Is(err, context.Canceled) {
		t.Fatalf("while never running: %v", err)
	}
	f.last().state, f.last().authURL = "NeedsLogin", "https://login.example.com/a"
	if _, err := h.DialContext(ctx, "tcp", closed); err == nil || err.Error() == "dialed through the node" {
		t.Fatalf("while waiting for sign-in: %v", err)
	}
}

func TestANetstackRefusalReadsAsTheSystemRefusalAndOtherErrorsPassThrough(t *testing.T) {
	refused := &net.OpError{Op: "connect", Net: "tcp", Err: errors.New("connection was refused")}
	if got := systemDialError(fmt.Errorf("dial: %w", refused)); !errors.Is(got, syscall.ECONNREFUSED) {
		t.Fatalf("refusal became %v", got)
	}
	other := &net.OpError{Op: "connect", Net: "tcp", Err: errors.New("no route to host")}
	if got := systemDialError(other); got != other {
		t.Fatalf("other error became %v", got)
	}
	if systemDialError(nil) != nil {
		t.Fatal("no error became an error")
	}
}
