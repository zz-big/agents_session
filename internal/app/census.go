package app

import (
	"context"

	"asx/internal/config"
	"asx/internal/model"
	"asx/internal/provider/all"
	"asx/internal/provider/linefile"
)

func Census(ctx context.Context, cfg config.Config) (map[model.Agent]*linefile.Census, error) {
	return all.Census(ctx, cfg.Home)
}
