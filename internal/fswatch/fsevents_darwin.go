//go:build darwin && cgo

package fswatch

import (
	"context"
	"time"
)

func New() Watcher { return &fsevents{} }

type fsevents struct{}

// Watch uses 200ms native latency. The native serial queue owns all sends;
// cancellation drains it before closing out, so callbacks cannot race close.
func (*fsevents) Watch(ctx context.Context, roots []string) (<-chan Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make(chan Event, 256)
	q, err := NewQueue()
	if err != nil {
		return nil, err
	}
	var streams []*Stream
	closeStreams := func() {
		for _, s := range streams {
			s.Close()
		}
		finalizeQueue(q)
	}
	for _, root := range roots {
		s, err := NewStream(q, root, 200*time.Millisecond, func(events []nativeEvent) {
			for _, ev := range events {
				deliver(out, Event{Path: ev.Path, Overflow: needsScan(ev.Flags)})
			}
		})
		if err != nil {
			closeStreams()
			return nil, err
		}
		streams = append(streams, s)
		if err = s.Start(); err != nil {
			closeStreams()
			return nil, err
		}
	}
	go func() { <-ctx.Done(); closeStreams(); close(out) }()
	return out, nil
}

// A saturated queue sacrifices one path for an overflow marker. Producers
// never wait for the consumer; reconciliation recovers every dropped path.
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

func needsScan(flags EventFlags) bool {
	return flags&(eventFlagMustScanSubDirs|eventFlagUserDropped|eventFlagKernelDropped|eventFlagEventIDsWrapped|0x20) != 0
}
