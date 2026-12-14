//go:build darwin && cgo

// Copyright (c) 2026 Kenn Software LLC. MIT License.
package fswatch

/*
#cgo darwin LDFLAGS: -framework CoreServices
#include "bridge_darwin.h"
*/
import "C"

import (
	"errors"
	"runtime"
	"runtime/cgo"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

const (
	callbackMaxEvents    = 8192
	callbackMaxPathBytes = 2 << 20

	eventFlagMustScanSubDirs eventFlags = 0x00000001
	eventFlagUserDropped     eventFlags = 0x00000002
	eventFlagKernelDropped   eventFlags = 0x00000004
	eventFlagEventIDsWrapped eventFlags = 0x00000008
	eventFlagRootChanged     eventFlags = 0x00000020
	eventFlagItemCreated     eventFlags = 0x00000100
)

var (
	errQueueUnavailable = errors.New("fsevents queue is unavailable")
	errStreamClosed     = errors.New("fsevents stream is closed")
)

type nativeEvent struct {
	Path  string
	ID    uint64
	Flags eventFlags
}

type eventFlags uint32

type eventQueue struct {
	mu     sync.Mutex
	native C.AVFSEventsQueueRef
	refs   uint64
}

type eventStream struct {
	mu     sync.Mutex
	native C.AVFSEventsStreamRef
	queue  *eventQueue
	handle cgo.Handle
	sink   func([]nativeEvent)

	started   bool
	stopping  atomic.Bool
	closeOnce sync.Once
}

func newEventQueue() (*eventQueue, error) {
	native := C.avFSEventsQueueCreate()
	if native == nil {
		return nil, errors.New("create FSEvents dispatch queue")
	}
	queue := &eventQueue{native: native, refs: 1}
	runtime.SetFinalizer(queue, finalizeQueue)
	return queue, nil
}

func newEventStream(q *eventQueue, root string, latency time.Duration, sink func([]nativeEvent)) (*eventStream, error) {
	if q == nil {
		return nil, errors.New("fsevents queue is nil")
	}
	if root == "" {
		return nil, errors.New("fsevents root is empty")
	}
	if latency < 0 {
		return nil, errors.New("fsevents latency is negative")
	}
	if sink == nil {
		return nil, errors.New("fsevents sink is nil")
	}

	nativeQueue, err := q.retain()
	if err != nil {
		return nil, err
	}
	stream := &eventStream{queue: q, sink: sink}
	stream.handle = cgo.NewHandle(stream)

	cRoot := C.CString(root)
	defer C.free(unsafe.Pointer(cRoot))
	stream.native = C.avFSEventsStreamCreate(
		nativeQueue,
		cRoot,
		C.double(latency.Seconds()),
		C.uintptr_t(stream.handle),
	)
	if stream.native == nil {
		stream.handle.Delete()
		q.release()
		return nil, errors.New("create FSEvents stream")
	}
	return stream, nil
}

func (s *eventStream) Start() error {
	if s == nil {
		return errStreamClosed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopping.Load() || s.native == nil {
		return errStreamClosed
	}
	if s.started {
		return nil
	}
	if !bool(C.avFSEventsStreamStart(s.native)) {
		return errors.New("start FSEvents stream")
	}
	s.started = true
	return nil
}

func (s *eventStream) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		s.stopping.Store(true)

		s.mu.Lock()
		native := s.native
		queue := s.queue
		started := s.started
		s.mu.Unlock()
		if native == nil {
			return
		}

		if started {
			C.avFSEventsStreamStop(native)
		}
		C.avFSEventsStreamInvalidate(native)
		queue.drain()
		C.avFSEventsStreamRelease(native)
		s.handle.Delete()
		queue.release()

		s.mu.Lock()
		s.native = nil
		s.queue = nil
		s.started = false
		s.handle = 0
		s.mu.Unlock()
	})
}

func (q *eventQueue) retain() (C.AVFSEventsQueueRef, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.native == nil {
		return nil, errQueueUnavailable
	}
	C.avFSEventsQueueRetain(q.native)
	q.refs++
	return q.native, nil
}

func (q *eventQueue) release() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.native == nil || q.refs <= 1 {
		return
	}
	C.avFSEventsQueueRelease(q.native)
	q.refs--
}

func (q *eventQueue) drain() {
	q.mu.Lock()
	native := q.native
	q.mu.Unlock()
	if native != nil {
		C.avFSEventsQueueDrain(native)
	}
}

func finalizeQueue(q *eventQueue) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.native == nil {
		return
	}
	C.avFSEventsQueueRelease(q.native)
	q.native = nil
	q.refs = 0
}

//export goFSEventsCallback
func goFSEventsCallback(
	handle C.uintptr_t,
	count C.size_t,
	paths **C.char,
	flags *C.uint32_t,
	ids *C.uint64_t,
) {
	stream := cgo.Handle(handle).Value().(*eventStream)
	if stream.stopping.Load() || count == 0 {
		return
	}
	if count > C.size_t(callbackMaxEvents) {
		stream.deliverCallback(
			[]nativeEvent{{Flags: eventFlagMustScanSubDirs}},
		)
		return
	}
	n := int(count)
	if n < 0 || C.size_t(n) != count {
		return
	}

	pathValues := unsafe.Slice(paths, n)
	flagValues := unsafe.Slice(flags, n)
	idValues := unsafe.Slice(ids, n)
	events := make([]nativeEvent, 0, n)
	copiedBytes := 0
	for i := range n {
		eventFlags := eventFlags(flagValues[i])
		if eventFlags&(eventFlagMustScanSubDirs|
			eventFlagUserDropped|
			eventFlagKernelDropped|
			eventFlagEventIDsWrapped) != 0 {
			stream.deliverCallback(
				[]nativeEvent{{Flags: eventFlagMustScanSubDirs}},
			)
			return
		}
		remaining := callbackMaxPathBytes - copiedBytes
		if pathValues[i] == nil {
			stream.deliverCallback(
				[]nativeEvent{{Flags: eventFlagMustScanSubDirs}},
			)
			return
		}
		pathLen := int(C.strnlen(pathValues[i], C.size_t(remaining+1)))
		if pathLen > remaining {
			stream.deliverCallback(
				[]nativeEvent{{Flags: eventFlagMustScanSubDirs}},
			)
			return
		}
		events = append(events, nativeEvent{
			Path:  C.GoStringN(pathValues[i], C.int(pathLen)),
			ID:    uint64(idValues[i]),
			Flags: eventFlags,
		})
		copiedBytes += pathLen
	}
	stream.deliverCallback(events)
}

func (s *eventStream) deliverCallback(events []nativeEvent) {
	if s.stopping.Load() {
		return
	}
	s.sink(events)
}
