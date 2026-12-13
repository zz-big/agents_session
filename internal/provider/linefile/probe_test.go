package linefile

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"asx/internal/provider"
)

func TestMetadataProbeBoundsAndCancellation(t *testing.T) {
	calls := 0
	err := probeLines(context.Background(), strings.NewReader(strings.Repeat("record\n", 1000)), func(int64, []byte) bool { calls++; return false })
	if !errors.Is(err, provider.ErrProjectUnknown) || calls != 64 {
		t.Fatalf("records: %d %v", calls, err)
	}
	err = probeLines(context.Background(), strings.NewReader(strings.Repeat("x", 2<<20)), func(int64, []byte) bool { t.Fatal("oversized record visited"); return false })
	if !errors.Is(err, provider.ErrProjectUnknown) {
		t.Fatalf("limit: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := probeLines(ctx, strings.NewReader("record\n"), func(int64, []byte) bool { t.Fatal("cancelled probe visited"); return true }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

func TestMetadataProbeGivesEachLineItsByteOffset(t *testing.T) {
	var offsets []int64
	_ = probeLines(context.Background(), strings.NewReader("ab\r\nc\n\ndef\n"), func(off int64, _ []byte) bool { offsets = append(offsets, off); return false })
	if fmt.Sprint(offsets) != "[0 4 6 7]" {
		t.Fatalf("offsets = %v", offsets)
	}
}

func TestMetadataProbeDoesNotAuthorizeAnIncompleteRecord(t *testing.T) {
	err := probeLines(context.Background(), strings.NewReader("metadata without newline"), func(int64, []byte) bool { return true })
	if !errors.Is(err, provider.ErrProjectUnknown) {
		t.Fatalf("partial record authorized: %v", err)
	}
}
