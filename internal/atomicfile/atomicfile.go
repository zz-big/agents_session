package atomicfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func Write(path string, data []byte, perm fs.FileMode) (err error) {
	base := filepath.Base(path)
	f, err := os.CreateTemp(filepath.Dir(path), "."+base+"-*.tmp")
	if err != nil {
		return fmt.Errorf("atomicfile: create %s: %w", base, err)
	}
	name := f.Name()
	defer func() {
		if closeErr := f.Close(); closeErr != nil && !errors.Is(closeErr, os.ErrClosed) && err == nil {
			err = fmt.Errorf("atomicfile: close %s: %w", base, closeErr)
		}
		if err != nil {
			if removeErr := os.Remove(name); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				err = fmt.Errorf("%w; temporary file cleanup: %v", err, removeErr)
			}
		}
	}()
	if _, err = f.Write(data); err != nil {
		return fmt.Errorf("atomicfile: write %s: %w", base, err)
	}
	if err = f.Chmod(perm); err != nil {
		return fmt.Errorf("atomicfile: set mode of %s: %w", base, err)
	}
	if err = f.Sync(); err != nil {
		return fmt.Errorf("atomicfile: sync %s: %w", base, err)
	}
	if err = f.Close(); err != nil {
		return fmt.Errorf("atomicfile: close %s: %w", base, err)
	}
	if err = os.Rename(name, path); err != nil {
		return fmt.Errorf("atomicfile: replace %s: %w", base, err)
	}
	return nil
}
