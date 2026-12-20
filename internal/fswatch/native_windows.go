package fswatch

import (
	"context"
	"encoding/binary"
	"errors"
	"path/filepath"
	"runtime"
	"sync"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

type directoryWatcher struct{}

func New() Watcher { return directoryWatcher{} }

func (directoryWatcher) Watch(ctx context.Context, roots []string) (<-chan Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var handles []windows.Handle
	for _, root := range roots {
		name, err := windows.UTF16PtrFromString(root)
		if err != nil {
			closeHandles(handles)
			return nil, err
		}
		handle, err := windows.CreateFile(name, windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
		if err != nil {
			closeHandles(handles)
			return nil, err
		}
		handles = append(handles, handle)
	}
	out := make(chan Event, 256)
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	var sendMu sync.Mutex
	emit := func(event Event) {
		sendMu.Lock()
		defer sendMu.Unlock()
		deliver(out, event)
	}
	ready := make(chan error, len(handles))
	for i, handle := range handles {
		wg.Go(func() {
			defer windows.CloseHandle(handle)
			defer cancel()
			var once sync.Once
			started := func(err error) { once.Do(func() { ready <- err }) }
			started(watchDirectory(ctx, roots[i], handle, emit, started))
		})
	}
	go func() {
		if len(handles) == 0 {
			<-ctx.Done()
		}
		wg.Wait()
		cancel()
		close(out)
	}()
	for range handles {
		if err := <-ready; err != nil {
			cancel()
			wg.Wait()
			return nil, err
		}
	}
	return out, nil
}

func closeHandles(handles []windows.Handle) {
	for _, handle := range handles {
		windows.CloseHandle(handle)
	}
}

func watchDirectory(ctx context.Context, root string, handle windows.Handle, emit func(Event), started func(error)) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	cancelled, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(cancelled)
	signalled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(signalled)
		windows.SetEvent(cancelled)
	})
	defer func() {
		if !stop() {
			<-signalled
		}
	}()
	buf := make([]byte, 64<<10)
	var pin runtime.Pinner
	pin.Pin(&buf[0])
	var operation windows.Overlapped
	pin.Pin(&operation)
	defer pin.Unpin()
	for ctx.Err() == nil {
		var count uint32
		operation = windows.Overlapped{HEvent: event}
		if err := windows.ResetEvent(event); err != nil {
			return err
		}
		mask := uint32(windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME | windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE | windows.FILE_NOTIFY_CHANGE_CREATION)
		err := windows.ReadDirectoryChanges(handle, &buf[0], uint32(len(buf)), true, mask, nil, &operation, 0)
		if err != nil && !errors.Is(err, windows.ERROR_IO_PENDING) {
			return err
		}
		started(nil)
		status, err := windows.WaitForMultipleObjects([]windows.Handle{event, cancelled}, false, windows.INFINITE)
		if err != nil || status != windows.WAIT_OBJECT_0 || ctx.Err() != nil {
			windows.CancelIoEx(handle, &operation)
			windows.GetOverlappedResult(handle, &operation, &count, true)
			if err == nil && ctx.Err() == nil {
				err = errors.New("fswatch: unexpected directory wait result")
			}
			return errors.Join(err, ctx.Err())
		}
		if err := windows.GetOverlappedResult(handle, &operation, &count, false); err != nil {
			if errors.Is(err, windows.ERROR_NOTIFY_ENUM_DIR) {
				emit(Event{Overflow: true})
				continue
			}
			return err
		}
		if count == 0 {
			emit(Event{Overflow: true})
			continue
		}
		notifyPaths(root, buf[:count], emit)
	}
	return ctx.Err()
}

func notifyPaths(root string, buf []byte, emit func(Event)) {
	for len(buf) >= 12 {
		next, size := int(binary.LittleEndian.Uint32(buf)), int(binary.LittleEndian.Uint32(buf[8:]))
		if size%2 != 0 || size > len(buf)-12 || next != 0 && (next < 12+size || next > len(buf)) {
			emit(Event{Overflow: true})
			return
		}
		name := make([]uint16, size/2)
		for i := range name {
			name[i] = binary.LittleEndian.Uint16(buf[12+i*2:])
		}
		emit(Event{Path: filepath.Join(root, string(utf16.Decode(name)))})
		if next == 0 {
			return
		}
		buf = buf[next:]
	}
	emit(Event{Overflow: true})
}
