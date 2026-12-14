package tailnet

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"asx/internal/remote"
)

func TestNodeNamesAreDNSLabelsPrefixedWithAsx(t *testing.T) {
	for in, want := range map[string]string{
		"Mac-Studio.local": "asx-mac-studio",
		"My Mac (2)":       "asx-my-mac-2",
		"":                 "asx",
		"---":              "asx",
	} {
		if got := NodeName(in); got != want {
			t.Errorf("NodeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestANodeStillWithoutALoginLinkOrConnectionAfterTwentySecondsIsStalled(t *testing.T) {
	since := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, c := range []struct {
		name    string
		st      remote.HostStatus
		elapsed time.Duration
		want    bool
	}{
		{"starting a while", remote.HostStatus{State: remote.HostStarting}, 19 * time.Second, false},
		{"starting too long", remote.HostStatus{State: remote.HostStarting}, 20 * time.Second, true},
		{"login without link too long", remote.HostStatus{State: remote.HostLogin}, time.Minute, true},
		{"login link waiting for the user", remote.HostStatus{State: remote.HostLogin, LoginURL: "https://login.example.com/a"}, time.Hour, false},
		{"running", remote.HostStatus{State: remote.HostRunning}, time.Hour, false},
		{"failed", remote.HostStatus{State: remote.HostFailed}, time.Hour, false},
	} {
		if got := stalled(c.st, since, since.Add(c.elapsed)); got != c.want {
			t.Errorf("%s: stalled = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestTheStallClockRestartsWhenTheNodeMovesOn(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	p := phase{since: start}
	login := remote.HostStatus{State: remote.HostLogin, LoginURL: "https://login.example.com/a"}
	if since := p.observe(remote.HostStatus{State: remote.HostStarting}, start.Add(time.Second)); since != start {
		t.Fatalf("first observation moved the clock to %v", since)
	}
	p.observe(login, start.Add(2*time.Second))
	afterLogin := start.Add(10 * time.Minute)
	since := p.observe(remote.HostStatus{State: remote.HostStarting}, afterLogin)
	if stalled(remote.HostStatus{State: remote.HostStarting}, since, afterLogin.Add(time.Second)) {
		t.Fatal("a node that just finished a long login is reported stalled")
	}
	if !stalled(remote.HostStatus{State: remote.HostStarting}, since, afterLogin.Add(stallAfter)) {
		t.Fatal("a node stuck after login is not reported stalled")
	}
}

func TestTailscaleStatesMapToHostStates(t *testing.T) {
	for _, c := range []struct {
		backend, authURL, dnsName string
		state                     remote.HostState
		loginURL, address         string
	}{
		{"Running", "", "asx-box.example.ts.net.", remote.HostRunning, "", "asx-box.example.ts.net"},
		{"NeedsLogin", "https://login.example.com/a", "", remote.HostLogin, "https://login.example.com/a", ""},
		{"NeedsLogin", "", "", remote.HostLogin, "", ""},
		{"NeedsMachineAuth", "", "", remote.HostLogin, "", ""},
		{"Starting", "", "", remote.HostStarting, "", ""},
		{"NoState", "", "", remote.HostStarting, "", ""},
		{"Stopped", "", "", remote.HostStarting, "", ""},
	} {
		state, loginURL, address := stateOf(c.backend, c.authURL, c.dnsName)
		if state != c.state || loginURL != c.loginURL || address != c.address {
			t.Errorf("%s: got %s %q %q, want %s %q %q", c.backend, state, loginURL, address, c.state, c.loginURL, c.address)
		}
	}
}

func TestTurningOffAfterAFailedStartShowsOff(t *testing.T) {
	access, err := remote.OpenAccess(filepath.Join(t.TempDir(), "remote-host.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	h := New(filepath.Join(t.TempDir(), "tailscale"), "box", remote.Source{}, access)
	h.failure = errors.New("remote: listen: boom")
	ctx := context.Background()
	if st := mustStatus(t, h); st.State != remote.HostFailed || st.Error == "" {
		t.Fatalf("before turning off: %+v", st)
	}
	if err := h.SetEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	if st := mustStatus(t, h); st.State != remote.HostOff || st.Error != "" {
		t.Fatalf("after turning off: %+v, want off", st)
	}
}

func TestRoutineProxyLinesAreDroppedAndOtherLogLinesKept(t *testing.T) {
	var out strings.Builder
	f := withoutRoutineProxyLines{&out}
	for _, line := range []string{
		"2026/01/02 03:04:05 tshttpproxy: using proxy \"http://127.0.0.1:1\" for URL: \"https://example.com/\"\n",
		"2026/01/02 03:04:05 tshttpproxy: CONNECT response from http://127.0.0.1:1 for target \"example.com:443\" (auth \"\"): 200\n",
		"2026/01/02 03:04:05 failed to get proxy Auth header for http://127.0.0.1:1; ignoring: boom\n",
	} {
		if n, err := f.Write([]byte(line)); err != nil || n != len(line) {
			t.Fatalf("write %q: %d, %v", line, n, err)
		}
	}
	if got := out.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "failed to get proxy Auth header") {
		t.Fatalf("kept %q", got)
	}
}

func TestAnUnreadableDeviceFileIsAnErrorNotAFailedNode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "remote-host.json")
	access, err := remote.OpenAccess(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := New(filepath.Join(t.TempDir(), "tailscale"), "box", remote.Source{}, access)
	if st, err := h.Status(context.Background()); err == nil || st.State != "" {
		t.Fatalf("got %+v, %v; want only an error", st, err)
	}
}
