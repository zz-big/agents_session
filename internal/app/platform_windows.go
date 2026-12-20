package app

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func lockExclusive(file *os.File) error {
	err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrInUse
	}
	return err
}

func commandFilename(name string) string { return name + ".exe" }

func eraseLock(string) error { return nil }

func onReadOnlyVolume(path string) (bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	var flags uint32
	err = windows.GetVolumeInformationByHandle(windows.Handle(file.Fd()), nil, 0, nil, nil, &flags, nil, 0)
	if err != nil {
		err = fmt.Errorf("app: inspect volume: %w", err)
	}
	return flags&windows.FILE_READ_ONLY_VOLUME != 0, errors.Join(err, file.Close())
}
