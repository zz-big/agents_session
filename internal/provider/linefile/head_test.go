package linefile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func headFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "head.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHeadStopsAtTheRecordAndByteBoundsAndOnCancellation(t *testing.T) {
	calls := 0
	stopped, err := Head(context.Background(), headFile(t, strings.Repeat("record\n", 1000)), nil, func(int64, []byte) bool { calls++; return false })
	if err != nil || stopped || calls != headRecords {
		t.Fatalf("records: %d %v %v", calls, stopped, err)
	}
	stopped, err = Head(context.Background(), headFile(t, strings.Repeat("x", 2<<20)+"\n"), nil, func(int64, []byte) bool { t.Fatal("oversized record visited"); return false })
	if err != nil || stopped {
		t.Fatalf("limit: %v %v", stopped, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Head(ctx, headFile(t, "record\n"), nil, func(int64, []byte) bool { t.Fatal("cancelled head visited"); return true }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

func TestHeadGivesEachLineWithItsNewlineAndByteOffsetLikeRead(t *testing.T) {
	var got []string
	_, err := Head(context.Background(), headFile(t, "ab\r\nc\n\ndef\n"), nil, func(off int64, line []byte) bool {
		got = append(got, fmt.Sprintf("%d:%q", off, line))
		return false
	})
	if err != nil || fmt.Sprint(got) != `[0:"ab\r\n" 4:"c\n" 6:"\n" 7:"def\n"]` {
		t.Fatalf("lines = %v %v", got, err)
	}
}

func TestHeadDoesNotDeliverAnIncompleteRecord(t *testing.T) {
	if _, err := Head(context.Background(), headFile(t, "metadata without newline"), nil, func(int64, []byte) bool { t.Fatal("partial record visited"); return true }); err != nil {
		t.Fatal(err)
	}
}
