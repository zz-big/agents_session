//go:build unix

package install

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func (i *Installer) CLIPath() string { return filepath.Join(i.home, ".local", "bin", i.name) }

func (i *Installer) CLIState() (State, error) {
	if i.cli == "" {
		return Unsupported, nil
	}
	path := i.CLIPath()
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Absent, nil
	}
	if err != nil {
		return "", fmt.Errorf("install: inspect command: %w", err)
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return Foreign, nil
	}
	target, err := os.Readlink(path)
	if err != nil {
		return "", fmt.Errorf("install: read command link: %w", err)
	}
	if target == i.cli {
		return Installed, nil
	}
	if !i.bundledCommand(target) {
		return Foreign, nil
	}
	if _, err := os.Stat(target); errors.Is(err, fs.ErrNotExist) {
		return Outdated, nil
	} else if err != nil {
		return "", fmt.Errorf("install: inspect linked command: %w", err)
	}
	return Foreign, nil
}

func (i *Installer) placeCommand() error {
	if err := os.Symlink(i.cli, i.CLIPath()); err != nil {
		return fmt.Errorf("install: link command: %w", err)
	}
	return nil
}

const noCommandHint = "; open asx from Applications"

func (i *Installer) bundledCommand(path string) bool {
	folder := filepath.Dir(path)
	contents := filepath.Dir(folder)
	return filepath.IsAbs(path) && filepath.Base(path) == i.name && filepath.Base(folder) == "MacOS" &&
		filepath.Base(contents) == "Contents" && filepath.Ext(filepath.Dir(contents)) == ".app"
}
