package provider_test

import (
	"asx/internal/provider"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMetadataProbeBoundsAndCancellation(t *testing.T) {
	calls := 0
	err := provider.ProbeMetadata(context.Background(), strings.NewReader(strings.Repeat("record\n", 1000)), func([]byte) (bool, error) { calls++; return false, nil })
	if !errors.Is(err, provider.ErrProjectUnknown) || calls != 64 {
		t.Fatalf("records: %d %v", calls, err)
	}
	err = provider.ProbeMetadata(context.Background(), strings.NewReader(strings.Repeat("x", 2<<20)), func([]byte) (bool, error) { t.Fatal("oversized record visited"); return false, nil })
	if !errors.Is(err, provider.ErrProjectUnknown) {
		t.Fatalf("limit: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := provider.ProbeMetadata(ctx, strings.NewReader("record\n"), func([]byte) (bool, error) { t.Fatal("cancelled probe visited"); return true, nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

func TestMetadataProbeDoesNotAuthorizeAnIncompleteRecord(t *testing.T) {
	err := provider.ProbeMetadata(context.Background(), strings.NewReader("metadata without newline"), func([]byte) (bool, error) { return true, nil })
	if !errors.Is(err, provider.ErrProjectUnknown) {
		t.Fatalf("partial record authorized: %v", err)
	}
}
