//go:build !darwin || !cgo

package fswatch

import (
	"context"
	"errors"
	"testing"
)

func TestWatchingOutsideMacOSIsUnsupported(t *testing.T) {
	if _, err := New().Watch(context.Background(), []string{"/Users/me"}); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
}
