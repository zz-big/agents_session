package snapshot

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func lock(dir string, wait bool) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK)
	if !wait {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	if err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, &windows.Overlapped{}); err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			err = errLocked
		}
		return nil, errors.Join(fmt.Errorf("snapshot: lock %s: %w", dir, err), f.Close())
	}
	return f, nil
}

func removeLocked(dir string, file *os.File) error {
	return errors.Join(file.Close(), os.RemoveAll(dir))
}

func eraseRootLock(root string) error {
	err := os.Remove(filepath.Join(root, ".lock"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
