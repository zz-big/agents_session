package claudecode

import (
	"context"
	"fmt"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/filesource"
)

func (p *Provider) parseMeta(_ context.Context, ref model.SourceRef) (provider.ParseResult, error) {
	kind, rel, ok := p.Locate(ref)
	id, isMeta := metaFrom(rel)
	if !ok || kind != metaSource || !isMeta {
		return provider.ParseResult{}, fmt.Errorf("claudecode: invalid subagent metadata source %s: %w", ref.Path, provider.ErrBroken)
	}
	var m struct {
		Description string `json:"description"`
	}
	return filesource.ParseMetadata(ref.Path, model.SessionKey{Agent: Agent, NativeID: id}, &m, func(r *assemble.Recorder) {
		if title := strings.TrimSpace(m.Description); title != "" {
			r.Title(title)
		}
	})
}
