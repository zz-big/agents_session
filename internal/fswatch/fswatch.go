// Package fswatch reports directory changes (FSEvents on macOS).
package fswatch

import "context"

type Event struct {
	Path string
	// Overflow: events were dropped; reconcile everything.
	Overflow bool
}

// Watcher's channel closes when ctx is done.
type Watcher interface {
	Watch(ctx context.Context, roots []string) (<-chan Event, error)
}
