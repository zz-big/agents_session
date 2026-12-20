package fswatch

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

type inotifyWatcher struct{}

func New() Watcher { return inotifyWatcher{} }

const watchMask = unix.IN_CREATE | unix.IN_MODIFY | unix.IN_CLOSE_WRITE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO |
	unix.IN_DELETE | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_ONLYDIR

type watchTree struct {
	file  *os.File
	dirs  map[int32]string
	roots map[int32]bool
}

func (inotifyWatcher) Watch(ctx context.Context, roots []string) (<-chan Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, fmt.Errorf("fswatch: start inotify: %w", err)
	}
	file := os.NewFile(uintptr(fd), "inotify")
	tree := &watchTree{file: file, dirs: make(map[int32]string), roots: make(map[int32]bool)}
	for _, root := range roots {
		if err := tree.add(root, true, nil); err != nil {
			return nil, errors.Join(err, file.Close())
		}
	}
	out := make(chan Event, 256)
	stop := context.AfterFunc(ctx, func() { file.Close() })
	go func() {
		defer close(out)
		tree.run(func(ev Event) { deliver(out, ev) })
		if stop() {
			file.Close()
		}
	}()
	return out, nil
}

func (t *watchTree) addWatch(dir string) (int, error) {
	conn, err := t.file.SyscallConn()
	if err != nil {
		return 0, err
	}
	var wd int
	var watchErr error
	if err := conn.Control(func(fd uintptr) { wd, watchErr = unix.InotifyAddWatch(int(fd), dir, watchMask) }); err != nil {
		return 0, err
	}
	return wd, watchErr
}

func (t *watchTree) add(dir string, root bool, emit func(Event)) error {
	wd, err := t.addWatch(dir)
	if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) {
		return nil
	}
	if errors.Is(err, unix.ENOSPC) {
		return fmt.Errorf("fswatch: watch %s: inotify watch limit reached (fs.inotify.max_user_watches): %w", dir, err)
	}
	if err != nil {
		return fmt.Errorf("fswatch: watch %s: %w", dir, err)
	}
	t.dirs[int32(wd)] = dir
	if root {
		t.roots[int32(wd)] = true
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("fswatch: list %s: %w", dir, err)
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if e.IsDir() {
			if err := t.add(path, false, emit); err != nil {
				return err
			}
		} else if emit != nil {
			emit(Event{Path: path})
		}
	}
	return nil
}

func (t *watchTree) run(emit func(Event)) {
	buf := make([]byte, 64<<10)
	for {
		n, err := t.file.Read(buf)
		if err != nil || !t.dispatch(buf[:n], emit) {
			return
		}
	}
}

func (t *watchTree) dispatch(buf []byte, emit func(Event)) bool {
	for len(buf) >= unix.SizeofInotifyEvent {
		wd := int32(binary.NativeEndian.Uint32(buf))
		mask := binary.NativeEndian.Uint32(buf[4:])
		size := int(binary.NativeEndian.Uint32(buf[12:]))
		if size > len(buf)-unix.SizeofInotifyEvent {
			emit(Event{Overflow: true})
			return true
		}
		name := buf[unix.SizeofInotifyEvent : unix.SizeofInotifyEvent+size]
		buf = buf[unix.SizeofInotifyEvent+size:]
		if i := bytes.IndexByte(name, 0); i >= 0 {
			name = name[:i]
		}
		if !t.handle(wd, mask, string(name), emit) {
			return false
		}
	}
	return true
}

func (t *watchTree) handle(wd int32, mask uint32, name string, emit func(Event)) bool {
	if mask&unix.IN_Q_OVERFLOW != 0 {
		emit(Event{Overflow: true})
		return true
	}
	dir, ok := t.dirs[wd]
	if !ok {
		return true
	}
	if mask&unix.IN_IGNORED != 0 {
		delete(t.dirs, wd)
		return !t.roots[wd]
	}
	if mask&unix.IN_MOVE_SELF != 0 && t.roots[wd] {
		return false
	}
	path := dir
	if name != "" {
		path = filepath.Join(dir, name)
	}
	emit(Event{Path: path})
	if mask&unix.IN_ISDIR != 0 && mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0 {
		return t.add(path, false, emit) == nil
	}
	return true
}
