package fswatch

import (
	"context"
	"errors"
	"fmt"
)

func New() Watcher { return &fsevents{} }

type fsevents struct{}

func (*fsevents) Watch(ctx context.Context, roots []string) (<-chan Event, error) {
	return nil, fmt.Errorf("fswatch: fsevents: %w", errors.ErrUnsupported) // TODO: implement
}
