package install

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func (i *Installer) CLIPath() string { return filepath.Join(i.home, ".local", "bin", i.name+".cmd") }

const commandPrefix = "@echo off\r\nsetlocal DisableDelayedExpansion\r\nrem asx managed command\r\n\""
const commandSuffix = "\" %*\r\n"

func commandContents(target string) string {
	return commandPrefix + strings.ReplaceAll(target, "%", "%%") + commandSuffix
}

func commandTarget(data string) string {
	if !strings.HasPrefix(data, commandPrefix) || !strings.HasSuffix(data, commandSuffix) {
		return ""
	}
	target := strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(data, commandPrefix), commandSuffix), "%%", "%")
	if !filepath.IsAbs(target) || strings.ContainsAny(target, "\r\n\"") || commandContents(target) != data {
		return ""
	}
	return target
}

func (i *Installer) CLIState() (State, error) {
	if i.cli == "" {
		return Unsupported, nil
	}
	info, err := os.Lstat(i.CLIPath())
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Lstat(filepath.Join(filepath.Dir(i.CLIPath()), i.name+".exe")); err == nil {
			return Foreign, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("install: inspect command: %w", err)
		}
		return Absent, nil
	}
	if err != nil {
		return "", fmt.Errorf("install: inspect command: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Foreign, nil
	}
	data, err := os.ReadFile(i.CLIPath())
	if err != nil {
		return "", fmt.Errorf("install: read command: %w", err)
	}
	target := commandTarget(string(data))
	if strings.EqualFold(target, i.cli) {
		return Installed, nil
	}
	if !strings.EqualFold(filepath.Base(target), i.name+".exe") {
		return Foreign, nil
	}
	if _, err := os.Stat(target); errors.Is(err, fs.ErrNotExist) {
		return Outdated, nil
	} else if err != nil {
		return "", fmt.Errorf("install: inspect command target: %w", err)
	}
	return Foreign, nil
}

const noCommandHint = ""

func (i *Installer) placeCommand() error {
	file, err := os.OpenFile(i.CLIPath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("install: write command: %w", err)
	}
	_, writeErr := file.WriteString(commandContents(i.cli))
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return errors.Join(fmt.Errorf("install: write command: %w", err), os.Remove(i.CLIPath()))
	}
	return nil
}
