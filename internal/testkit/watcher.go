package testkit

import (
	"context"
	"sync"

	"asx/internal/fswatch"
)

// Watcher is a manual fswatch.Watcher: tests push events with Send.
type Watcher struct {
	in    chan fswatch.Event
	mu    sync.Mutex
	roots []string
}

var _ fswatch.Watcher = (*Watcher)(nil)

func NewWatcher() *Watcher { return &Watcher{in: make(chan fswatch.Event, 64)} }

// Send delivers an event to the active Watch call.
func (w *Watcher) Send(ev fswatch.Event) { w.in <- ev }

// Roots returns the roots passed to the last Watch call.
func (w *Watcher) Roots() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.roots...)
}

func (w *Watcher) Watch(ctx context.Context, roots []string) (<-chan fswatch.Event, error) {
	w.mu.Lock()
	w.roots = append([]string(nil), roots...)
	w.mu.Unlock()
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
