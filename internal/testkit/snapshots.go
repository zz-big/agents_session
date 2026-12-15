package testkit

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

type Snapshots struct{ T testing.TB }

func (s Snapshots) Acquire(_ context.Context, sources []string) ([]string, func(), error) {
	dir := s.T.TempDir()
	out := make([]string, len(sources))
	for i, src := range sources {
		data, err := os.ReadFile(src)
		if errors.Is(err, fs.ErrNotExist) && i > 0 {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		out[i] = filepath.Join(dir, filepath.Base(src))
		if err := os.WriteFile(out[i], data, 0o600); err != nil {
			return nil, nil, err
		}
	}
	return out, func() {}, nil
}
