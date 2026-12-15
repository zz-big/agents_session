package app

import (
	"context"
	"strings"

	"asx/internal/model"
	"asx/internal/provider/all"
	"asx/internal/provider/linefile"
	"asx/internal/service"
	"asx/internal/store"
)

func Health(ctx context.Context, s store.ReadOnly) (map[model.Agent]service.AgentHealth, error) {
	formats := service.RecordFormats{
		CompareVersions: all.CompareVersions,
		UnknownKind:     func(key string) string { return strings.TrimPrefix(key, linefile.UnknownKey("")) },
	}
	for _, p := range all.Providers(all.Deps{}) {
		formats.Verified = append(formats.Verified, service.VerifiedAgent{Agent: p.Info().Agent, Version: p.Info().Verified})
	}
	return service.Health(ctx, s, formats)
}
