package main

import (
	"net/http"
	"net/http/httptest"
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
		Agent     string `json:"agent"`
		SessionID string `json:"session_id"`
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
		t.Fatal("a plain list reached the other machine; only --machine should")
	}
	if rows := decode[listed](t, successful(t, d, "list", "--json", "--machine", otherMac)); len(rows.Sessions) == 0 {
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

func TestReadQueriesAnotherMachineOnlyWhenNamed(t *testing.T) {
	cfg := settings(t)
	d := depsFor(cfg)
	emptyDatabase(t, d)
	d.dial = dialing(remoteHost(t))
	if _, err := remote.AddMachine(cfg.DataDir, otherMac); err != nil {
		t.Fatal(err)
	}
	rows := decode[listed](t, successful(t, d, "list", "--json", "--machine", otherMac))
	ref := rows.Sessions[0].Agent + "/" + rows.Sessions[0].SessionID
	if code, _, stderr := invoke(t, d, "read", ref); code != 1 || !strings.Contains(stderr, "not found") {
		t.Fatalf("without --machine: exit=%d stderr=%s", code, stderr)
	}
	if out := successful(t, d, "read", ref, "--machine", otherMac); !strings.Contains(string(out), rows.Sessions[0].SessionID) {
		t.Fatalf("with --machine: %s", out)
	}
	if out := successful(t, d, "read", "latest", "--machine", otherMac); !strings.Contains(string(out), rows.Sessions[0].SessionID) {
		t.Fatalf("latest with --machine: %s", out)
	}
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func dialFailing(err error) func(string) (service.MachineReader, error) {
	return func(host string) (service.MachineReader, error) {
		return remote.NewClient("http://"+host, &http.Client{Transport: failingTransport{err}}), nil
	}
}
