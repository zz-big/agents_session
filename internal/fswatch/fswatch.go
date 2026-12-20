package fswatch

import "context"

type Event struct {
	Path     string
	Overflow bool
}

type Watcher interface {
	Watch(ctx context.Context, roots []string) (<-chan Event, error)
}

func deliver(out chan Event, ev Event) {
	select {
	case out <- ev:
		return
	default:
	}
	select {
	case <-out:
	default:
	}
	select {
	case out <- Event{Overflow: true}:
	default:
	}
}
