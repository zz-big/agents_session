//go:build unix

package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

func lockExclusive(file *os.File) error {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrInUse
	}
	return err
}

func commandFilename(name string) string { return name }

func eraseLock(dir string) error {
	if err := os.Remove(filepath.Join(dir, lockFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return removeIfEmpty(dir)
}

func onReadOnlyVolume(path string) (bool, error) {
	const mountReadOnly = 1
	var volume syscall.Statfs_t
	if err := syscall.Statfs(path, &volume); err != nil {
		return false, fmt.Errorf("app: inspect volume: %w", err)
	}
	return volume.Flags&mountReadOnly != 0, nil
}
