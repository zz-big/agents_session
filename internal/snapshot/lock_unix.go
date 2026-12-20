//go:build unix

package snapshot

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

func lock(dir string, wait bool) (*os.File, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	flags := syscall.LOCK_EX
	if !wait {
		flags |= syscall.LOCK_NB
	}
	if err := syscall.Flock(int(f.Fd()), flags); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			err = errLocked
		}
		return nil, errors.Join(fmt.Errorf("snapshot: lock %s: %w", dir, err), f.Close())
	}
	return f, nil
}

func removeLocked(dir string, file *os.File) error {
	return errors.Join(os.RemoveAll(dir), file.Close())
}

func eraseRootLock(string) error { return nil }
