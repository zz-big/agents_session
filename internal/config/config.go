// Package config provides paths and runtime settings.
package config

import (
	"os"
	"path/filepath"
	"time"
)

type Config struct {
	Home    string // agent data is discovered under it
	DataDir string // ~/Library/Application Support/asx
	DBPath  string

	ReconcileInterval time.Duration
	Debounce          time.Duration
	MaxParallelParse  int
	MaxBatchBytes     int64
}

func Default() (Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, err
	}
	dir := filepath.Join(home, "Library", "Application Support", "asx")
	return Config{
		Home:              home,
		DataDir:           dir,
		DBPath:            filepath.Join(dir, "asx.db"),
		ReconcileInterval: time.Hour,
		Debounce:          time.Second,
		MaxParallelParse:  2,
		MaxBatchBytes:     4 << 20,
	}, nil
}
