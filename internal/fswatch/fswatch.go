package fswatch

import "context"

type Event struct {
	Path     string
	Overflow bool
}

type Watcher interface {
	Watch(ctx context.Context, roots []string) (<-chan Event, error)
}
