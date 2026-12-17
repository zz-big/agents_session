package app

import (
	"context"
	"errors"
	"path/filepath"

	"asx/internal/config"
	"asx/internal/model"
	"asx/internal/provider/all"
	"asx/internal/provider/linefile"
	"asx/internal/snapshot"
)

func Census(ctx context.Context, cfg config.Config) (census map[model.Agent]*linefile.Census, problems []string, err error) {
	snaps := snapshot.New(filepath.Join(cfg.DataDir, snapshotsDir))
	deps := all.Deps{Home: cfg.Home, Snapshots: snaps}
	census, err = all.Census(ctx, deps)
	if err = errors.Join(err, snaps.Close()); err != nil {
		return nil, nil, err
	}
	return census, all.Problems(deps, census), nil
}
