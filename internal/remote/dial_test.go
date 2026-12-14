package remote_test

import (
	"testing"

	"asx/internal/remote"
)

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
