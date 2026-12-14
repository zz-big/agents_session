package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"asx/internal/remote"
	"asx/internal/service"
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

func dialing(url string) func(string) (service.MachineReader, error) {
	return func(host string) (service.MachineReader, error) {
		if host != "asx-mac.example.ts.net" {
			return remote.Dial(host)
		}
		return remote.NewClient(url, http.DefaultClient), nil
	}
}

const otherMac = "asx-mac.example.ts.net"

func emptyDatabase(t *testing.T, d dependencies) {
	t.Helper()
	successful(t, d, "projects", "add", "/workspace/empty")
	successful(t, d, "capture")
}

type listed struct {
	Sessions []struct {
		Machine   *string `json:"machine"`
		Agent     string  `json:"agent"`
		SessionID string  `json:"session_id"`
	} `json:"sessions"`
	Next *string `json:"next"`
}

func TestRemoteAddChecksTheMachineThenListsAndRemovesIt(t *testing.T) {
	cfg := settings(t)
	d := depsFor(cfg)
	d.dial = dialing(remoteHost(t))
	if out := string(successful(t, d, "remote", "add", otherMac)); !strings.Contains(out, "added "+otherMac) || !strings.Contains(out, "sessions") {
		t.Fatalf("remote add printed %q", out)
	}
	overview := decode[remoteOverview](t, successful(t, d, "remote", "--json"))
	if len(overview.Machines) != 1 || overview.Machines[0].Host != otherMac || !overview.Machines[0].Reachable || overview.Machines[0].Sessions == 0 {
		t.Fatalf("overview %+v", overview)
	}
	if code, _, _ := invoke(t, d, "list"); code != 1 {
		t.Fatal("a plain list reached the other machine; only --machine and --all should")
	}
	if rows := decode[listed](t, successful(t, d, "list", "--json", "--machine", otherMac)); len(rows.Sessions) == 0 || rows.Sessions[0].Machine != nil {
		t.Fatalf("--machine rows %+v", rows)
	}
	successful(t, d, "remote", "remove", otherMac)
	if hosts, err := remote.LoadMachines(cfg.DataDir); err != nil || len(hosts) != 0 {
		t.Fatalf("after remove: %v, %v", hosts, err)
	}
	if code, _, stderr := invoke(t, d, "remote", "remove", otherMac); code != 1 || !strings.Contains(stderr, "no such machine") {
		t.Fatalf("removing twice: exit=%d stderr=%s", code, stderr)
	}
}

func TestListAllMergesEveryMachineMarksEachRowAndSkipsTheUnreachable(t *testing.T) {
	cfg, _ := captured(t)
	d := depsFor(cfg)
	d.dial = dialing(remoteHost(t))
	for _, host := range []string{otherMac, "asx-gone.example.ts.net"} {
		if _, err := remote.AddMachine(cfg.DataDir, host); err != nil {
			t.Fatal(err)
		}
	}
	gone := d.dial
	d.dial = func(host string) (service.MachineReader, error) {
		if host == "asx-gone.example.ts.net" {
			return dialFailing(&net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded})(host)
		}
		return gone(host)
	}
	here := decode[listed](t, successful(t, d, "list", "--json"))
	code, out, stderr := invoke(t, d, "list", "--json", "--all")
	if code != 0 || !strings.Contains(stderr, "skipped asx-gone.example.ts.net") {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	all := decode[listed](t, out)
	machines := map[string]int{}
	for _, row := range all.Sessions {
		if row.Machine == nil {
			t.Fatalf("row without machine: %+v", row)
		}
		machines[*row.Machine]++
	}
	if machines["local"] != len(here.Sessions) || machines[otherMac] != len(here.Sessions) || len(machines) != 2 {
		t.Fatalf("rows per machine %v, want %d each", machines, len(here.Sessions))
	}
	_, text, _ := invoke(t, d, "list", "--all", "--limit", "1")
	if !strings.HasPrefix(string(text), "local  ") && !strings.HasPrefix(string(text), otherMac+"  ") || !strings.Contains(string(text), "--all") {
		t.Fatalf("text page %q", text)
	}
	if code, _, stderr := invoke(t, d, "search", "Old", "--all", "--sort", "relevance"); code != 1 || !strings.Contains(stderr, "relevance") {
		t.Fatalf("relevance across machines: exit=%d stderr=%s", code, stderr)
	}
}

func TestReadFindsASessionOnAnotherMachineWhenThisOneLacksIt(t *testing.T) {
	cfg := settings(t)
	d := depsFor(cfg)
	emptyDatabase(t, d)
	d.dial = dialing(remoteHost(t))
	rows := decode[listed](t, successful(t, d, "list", "--json", "--machine", otherMac))
	ref := rows.Sessions[0].Agent + "/" + rows.Sessions[0].SessionID
	if code, _, stderr := invoke(t, d, "read", ref); code != 1 || !strings.Contains(stderr, "not found") {
		t.Fatalf("with no machines added: exit=%d stderr=%s", code, stderr)
	}
	if _, err := remote.AddMachine(cfg.DataDir, otherMac); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := invoke(t, d, "read", ref)
	if code != 0 || !strings.Contains(stderr, ref+" is on "+otherMac) || !strings.Contains(string(out), rows.Sessions[0].SessionID) {
		t.Fatalf("exit=%d stderr=%s out=%s", code, stderr, out)
	}
	if code, out, _ := invoke(t, d, "read", "latest", "--all"); code != 0 || !strings.Contains(string(out), rows.Sessions[0].SessionID) {
		t.Fatalf("latest --all: exit=%d out=%s", code, out)
	}
}

func TestHereIsRefusedForOtherMachinesBecauseFoldersDifferBetweenThem(t *testing.T) {
	d := depsFor(settings(t))
	d.dial = dialing(remoteHost(t))
	d.cwd = "/Users/me/team/project"
	for _, args := range [][]string{{"list", "--here", "--machine", otherMac}, {"list", "--here", "--all"}} {
		code, _, stderr := invoke(t, d, args...)
		if code != 1 || !strings.Contains(stderr, "--here") || !strings.Contains(stderr, "--repo") {
			t.Fatalf("%v: exit=%d stderr=%s", args, code, stderr)
		}
	}
}

func TestRemoteAddRefusesAHostThatIsNotServingAndSaysHowToTurnItOn(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	cfg := settings(t)
	d := depsFor(cfg)
	d.dial = dialing(url)
	if code, _, stderr := invoke(t, d, "remote", "add", otherMac); code != 1 || !strings.Contains(stderr, "not serving asx") || !strings.Contains(stderr, "asx remote serve") {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if hosts, err := remote.LoadMachines(cfg.DataDir); err != nil || len(hosts) != 0 {
		t.Fatalf("saved %v, %v for an unreachable host", hosts, err)
	}
}

func TestRemoteRejectsMalformedArguments(t *testing.T) {
	d := depsFor(settings(t))
	for _, args := range [][]string{{"remote", "use", "asx-mac"}, {"remote", "off"}, {"remote", "add"}, {"remote", "sideways"}, {"remote", "add", "a", "b"}, {"remote", "allow"}, {"remote", "serve", "now"}, {"remote", "devices", "x"}, {"remote", "remove", "a", "--json"}, {"list", "--all", "--machine", "asx-mac"}} {
		if code, _, _ := invoke(t, d, args...); code != 2 {
			t.Errorf("%v: exit=%d, want 2", args, code)
		}
	}
}

func TestLocalFailuresCarryNoTailscaleHint(t *testing.T) {
	d := depsFor(settings(t))
	if code, _, stderr := invoke(t, d, "list"); code != 1 || strings.Contains(stderr, "tailscale") {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func dialFailing(err error) func(string) (service.MachineReader, error) {
	return func(host string) (service.MachineReader, error) {
		return remote.NewClient("http://"+host, &http.Client{Transport: failingTransport{err}}), nil
	}
}

func TestUnreachableHostsGetTheHintForTheirCause(t *testing.T) {
	d := depsFor(settings(t))
	d.dial = dialFailing(&net.DNSError{Err: "no such host", Name: "asx-mac.example.ts.net", IsNotFound: true})
	code, _, stderr := invoke(t, d, "list", "--machine", "asx-mac.example.ts.net")
	if code != 1 || !strings.Contains(stderr, "tailscale up") || !strings.Contains(stderr, "check the name") || strings.Contains(stderr, "awake") {
		t.Fatalf("unknown host: exit=%d stderr=%s", code, stderr)
	}
	d.dial = dialFailing(&net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded})
	code, _, stderr = invoke(t, d, "list", "--machine", "asx-mac.example.ts.net")
	if code != 1 || !strings.Contains(stderr, "does not answer") || !strings.Contains(stderr, "awake") || strings.Contains(stderr, "tailscale up") {
		t.Fatalf("no answer: exit=%d stderr=%s", code, stderr)
	}
}

func TestReaderOfRefusesAMachineThatWasNotOpenedInsteadOfReadingAnother(t *testing.T) {
	machines := []service.Machine{{Name: "", Reader: nil}}
	if _, err := readerOf(machines, "asx-studio"); err == nil {
		t.Fatal("an unopened machine resolved to another machine's reader")
	}
	if _, err := readerOf(machines, ""); err != nil {
		t.Fatal(err)
	}
}
