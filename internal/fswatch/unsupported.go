//go:build (!darwin || !cgo) && !windows && !linux

package fswatch

import (
	"context"
	"errors"
	"fmt"
)

type unsupported struct{}

func New() Watcher { return unsupported{} }

func (unsupported) Watch(context.Context, []string) (<-chan Event, error) {
	return nil, fmt.Errorf("fswatch: watching folders is unavailable on this platform: %w", errors.ErrUnsupported)
}
