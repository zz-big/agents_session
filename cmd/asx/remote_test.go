package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"asx/internal/remote"
	"asx/internal/store"
	"asx/internal/testkit"
)

func remoteHost(t *testing.T) string {
	t.Helper()
	hostCfg, _ := captured(t)
	db := testkit.ReadOnlyStore(t, hostCfg.DBPath)
	srv := httptest.NewServer(remote.Handler(remote.Source{Reader: db, Projects: func() []string { return nil }}, func(*http.Request) error { return nil }, func(err error) { t.Errorf("reply failed: %v", err) }))
	t.Cleanup(srv.Close)
	return srv.URL
}

func dialing(url string) func(string) (store.Reader, error) {
	return func(host string) (store.Reader, error) {
		if host != "asx-mac.example.ts.net" {
			return remote.Dial(host)
		}
		return remote.NewClient(url, http.DefaultClient), nil
	}
}

func TestQueriesGoToTheDefaultRemoteHostUntilItIsTurnedOff(t *testing.T) {
	url := remoteHost(t)
	d := depsFor(settings(t))
	d.dial = dialing(url)
	if out := string(successful(t, d, "remote", "use", "asx-mac.example.ts.net")); !strings.Contains(out, "asx-mac.example.ts.net") || !strings.Contains(out, "sessions") {
		t.Fatalf("remote use printed %q", out)
	}
	rows := decode[struct {
		Sessions []struct{ Agent string } `json:"sessions"`
	}](t, successful(t, d, "list", "--json"))
	if len(rows.Sessions) == 0 {
		t.Fatal("no sessions from the remote host")
	}
	if code, _, stderr := invoke(t, d, "list", "--local"); code != 1 || !strings.Contains(stderr, "database not found") {
		t.Fatalf("--local: exit=%d stderr=%s", code, stderr)
	}
	successful(t, d, "remote", "off")
	if code, _, _ := invoke(t, d, "list"); code != 1 {
		t.Fatalf("list after remote off reached the remote host")
	}
}

func TestHereIsRefusedForARemoteHostBecauseFoldersDifferBetweenMachines(t *testing.T) {
	d := depsFor(settings(t))
	d.dial = dialing(remoteHost(t))
	d.cwd = "/Users/me/team/project"
	code, _, stderr := invoke(t, d, "list", "--here", "--remote", "asx-mac.example.ts.net")
	if code != 1 || !strings.Contains(stderr, "--here") || !strings.Contains(stderr, "--repo") {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
}

func TestRemoteUseRefusesAHostThatIsNotServingAndSaysHowToTurnItOn(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	cfg := settings(t)
	d := depsFor(cfg)
	d.dial = dialing(url)
	if code, _, stderr := invoke(t, d, "remote", "use", "asx-mac.example.ts.net"); code != 1 || !strings.Contains(stderr, "not serving asx") || !strings.Contains(stderr, "asx remote serve") {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if host, err := remote.LoadTarget(cfg.DataDir); err != nil || host != "" {
		t.Fatalf("saved %q, %v for an unreachable host", host, err)
	}
}

func TestRemoteRejectsMalformedArguments(t *testing.T) {
	d := depsFor(settings(t))
	for _, args := range [][]string{{"remote", "use"}, {"remote", "sideways"}, {"remote", "use", "a", "b"}, {"remote", "allow"}, {"remote", "serve", "now"}, {"remote", "devices", "x"}} {
		if code, _, _ := invoke(t, d, args...); code != 2 {
			t.Errorf("%v: exit=%d, want 2", args, code)
		}
	}
	if code, _, _ := invoke(t, d, "list", "--local", "--remote", "asx-mac"); code != 1 {
		t.Errorf("--local with --remote: exit=%d", code)
	}
}

func TestLocalFailuresCarryNoTailscaleHint(t *testing.T) {
	d := depsFor(settings(t))
	if code, _, stderr := invoke(t, d, "list", "--local"); code != 1 || strings.Contains(stderr, "tailscale") {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func dialFailing(err error) func(string) (store.Reader, error) {
	return func(host string) (store.Reader, error) {
		return remote.NewClient("http://"+host, &http.Client{Transport: failingTransport{err}}), nil
	}
}

func TestUnreachableHostsGetTheHintForTheirCause(t *testing.T) {
	d := depsFor(settings(t))
	d.dial = dialFailing(&net.DNSError{Err: "no such host", Name: "asx-mac.example.ts.net", IsNotFound: true})
	code, _, stderr := invoke(t, d, "list", "--remote", "asx-mac.example.ts.net")
	if code != 1 || !strings.Contains(stderr, "tailscale up") || !strings.Contains(stderr, "check the name") || strings.Contains(stderr, "awake") {
		t.Fatalf("unknown host: exit=%d stderr=%s", code, stderr)
	}
	d.dial = dialFailing(&net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded})
	code, _, stderr = invoke(t, d, "list", "--remote", "asx-mac.example.ts.net")
	if code != 1 || !strings.Contains(stderr, "does not answer") || !strings.Contains(stderr, "awake") || strings.Contains(stderr, "tailscale up") {
		t.Fatalf("no answer: exit=%d stderr=%s", code, stderr)
	}
}
