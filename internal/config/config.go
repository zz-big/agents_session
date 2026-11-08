// Package config provides paths and runtime settings.
package config

import (
	"os"
	"path/filepath"
	"time"
)

// Environment variables that relocate everything the app reads or writes.
// Production leaves both unset; the dev stack (Makefile) points them into
// the project's .local directory so development never touches real data.
const (
	EnvAgentHome = "ASX_AGENT_HOME" // where agent data is discovered (default: user home)
	EnvDataDir   = "ASX_DATA_DIR"   // where asx keeps its database (default: Application Support)
)

type Config struct {
	Home    string // agent data is discovered under it
	DataDir string
	DBPath  string

	ReconcileInterval time.Duration
	Debounce          time.Duration
	MaxParallelParse  int
	MaxBatchBytes     int64
}

// Default reads the process environment.
func Default() (Config, error) { return Load(os.Getenv, os.UserHomeDir) }

// Load builds the configuration from getenv, falling back to userHome for
// unset paths. Relative paths are made absolute.
func Load(getenv func(string) string, userHome func() (string, error)) (Config, error) {
	home, dataDir := getenv(EnvAgentHome), getenv(EnvDataDir)
	if home == "" || dataDir == "" {
		h, err := userHome()
		if err != nil {
			return Config{}, err
		}
		if home == "" {
			home = h
		}
		if dataDir == "" {
			dataDir = filepath.Join(h, "Library", "Application Support", "asx")
		}
	}
	var err error
	if home, err = filepath.Abs(home); err != nil {
		return Config{}, err
	}
	if dataDir, err = filepath.Abs(dataDir); err != nil {
		return Config{}, err
	}
	return Config{
		Home:              home,
		DataDir:           dataDir,
		DBPath:            filepath.Join(dataDir, "asx.db"),
		ReconcileInterval: time.Hour,
		Debounce:          time.Second,
		MaxParallelParse:  2,
		MaxBatchBytes:     4 << 20,
	}, nil
}
