package config

import (
	"os"
	"path/filepath"
	"time"
)

var channel, version string

const Repository = "https://github.com/zz-big/agents_session"

const (
	EnvAgentHome = "ASX_AGENT_HOME"
	EnvDataDir   = "ASX_DATA_DIR"
)

func Channel() string { return channel }

func Version() string { return version }

func Name() string {
	if channel == "" {
		return "asx"
	}
	return "asx-" + channel
}

type Config struct {
	Home    string
	DataDir string
	DBPath  string

	ReconcileInterval time.Duration
	Debounce          time.Duration
	ActiveWindow      time.Duration
	MaxParallelParse  int
	MaxBatchBytes     int64
}

func Default() (Config, error) { return Load(os.Getenv, os.UserHomeDir) }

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
			dataDir = filepath.Join(h, "."+Name())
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
		ActiveWindow:      30 * time.Minute,
		MaxParallelParse:  2,
		MaxBatchBytes:     4 << 20,
	}, nil
}
