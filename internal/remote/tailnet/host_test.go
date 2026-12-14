package tailnet

import (
	"testing"

	"asx/internal/remote"
)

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
