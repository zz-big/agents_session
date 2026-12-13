package opencode

import (
	"errors"
	"testing"

	"asx/internal/provider"
)

func TestUnimplementedProviderDeclaresEveryFieldMissing(t *testing.T) {
	info := New("/Users/me").Info()
	for _, f := range provider.Fields {
		if info.Coverage[f] != provider.Missing {
			t.Errorf("%s declared %v", f, info.Coverage[f])
		}
	}
	if _, err := New("/Users/me").Discover(t.Context()); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("Discover error %v", err)
	}
}
