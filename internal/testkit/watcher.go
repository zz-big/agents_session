package testkit

import (
	"context"

	"asx/internal/fswatch"
)

type Watcher struct {
	in chan fswatch.Event
}

var _ fswatch.Watcher = (*Watcher)(nil)

func NewWatcher() *Watcher { return &Watcher{in: make(chan fswatch.Event, 64)} }

func (w *Watcher) Send(ev fswatch.Event) { w.in <- ev }

func (w *Watcher) Watch(ctx context.Context, roots []string) (<-chan fswatch.Event, error) {
	out := make(chan fswatch.Event)
	go func() {
		defer close(out)
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-w.in:
				select {
				case out <- ev:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, nil
}
