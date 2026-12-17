package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"

	"asx/internal/config"
	"asx/internal/projects"
	"asx/internal/remote"
	"asx/internal/snapshot"
)

const (
	lockFile     = "asx.lock"
	windowFile   = "window.json"
	snapshotsDir = "snapshots"
	nodeDir      = "tailscale"
)

func WindowFile(dataDir string) string { return filepath.Join(dataDir, windowFile) }

func (c *Core) eraseData(cfg config.Config) error {
	if err := c.halt(); err != nil {
		return fmt.Errorf("app: stop before erasing data: %w", err)
	}
	if err := eraseDataDir(cfg); err != nil {
		return fmt.Errorf("app: erase data: %w", err)
	}
	return nil
}

func eraseDataDir(cfg config.Config) error {
	entries, err := os.ReadDir(cfg.DataDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	settings := []string{projects.SettingsFile, filepath.Base(remote.MachinesFile(cfg.DataDir)), filepath.Base(remote.AccessFile(cfg.DataDir)), windowFile}
	database := filepath.Base(cfg.DBPath)
	files := append([]string{database, database + "-wal", database + "-shm"}, settings...)
	var errs []error
	for _, e := range entries {
		if !e.IsDir() && (slices.Contains(files, e.Name()) || isTemporaryCopy(e.Name(), settings)) {
			errs = append(errs, os.Remove(filepath.Join(cfg.DataDir, e.Name())))
		}
	}
	snapshots := filepath.Join(cfg.DataDir, snapshotsDir)
	errs = append(errs, os.RemoveAll(filepath.Join(cfg.DataDir, nodeDir)), snapshot.Erase(snapshots), removeIfEmpty(snapshots))
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(cfg.DataDir, lockFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return removeIfEmpty(cfg.DataDir)
}

func isTemporaryCopy(name string, files []string) bool {
	return slices.ContainsFunc(files, func(file string) bool {
		match, err := path.Match("."+file+"-*.tmp", name)
		return err == nil && match
	})
}

func removeIfEmpty(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || len(entries) > 0 {
		return err
	}
	return os.Remove(dir)
}
