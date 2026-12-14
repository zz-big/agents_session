package remote_test

import (
	"testing"

	"asx/internal/remote"
)

func TestTheDefaultHostIsRememberedAndCleared(t *testing.T) {
	dir := t.TempDir()
	if host, err := remote.LoadTarget(dir); err != nil || host != "" {
		t.Fatalf("got %q, %v before any choice", host, err)
	}
	if err := remote.SaveTarget(dir, "asx-mac.example.ts.net"); err != nil {
		t.Fatal(err)
	}
	if host, err := remote.LoadTarget(dir); err != nil || host != "asx-mac.example.ts.net" {
		t.Fatalf("got %q, %v", host, err)
	}
	if err := remote.ClearTarget(dir); err != nil {
		t.Fatal(err)
	}
	if err := remote.ClearTarget(dir); err != nil {
		t.Fatalf("clearing twice: %v", err)
	}
	if host, err := remote.LoadTarget(dir); err != nil || host != "" {
		t.Fatalf("got %q, %v after clearing", host, err)
	}
}

func TestHostsMustBePlainNamesWithoutSchemesOrPaths(t *testing.T) {
	for _, bad := range []string{"", "http://asx-mac", "asx-mac/v1", "asx mac", "-asx", "asx-mac:80"} {
		if remote.ValidHost(bad) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, good := range []string{"asx-mac", "asx-mac.example.ts.net", "100.64.0.1"} {
		if err := remote.ValidHost(good); err != nil {
			t.Errorf("rejected %q: %v", good, err)
		}
	}
}
