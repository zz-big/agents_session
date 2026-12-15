package grokbuild

import (
	"context"
	"fmt"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/filesource"
)

type meta struct {
	SessionID string `json:"sessionId"`
	Title     string `json:"title"`
}

func (p *Provider) metaRef(ref model.SourceRef) (string, bool) {
	if kind, rel, ok := p.native.Locate(ref); ok && kind == metaSource {
		return metaFrom(rel)
	}
	return "", false
}

func (p *Provider) parseMeta(_ context.Context, ref model.SourceRef) (provider.ParseResult, error) {
	id, ok := p.metaRef(ref)
	if !ok {
		return provider.ParseResult{}, fmt.Errorf("grokbuild: invalid metadata source %s: %w", ref.Path, provider.ErrBroken)
	}
	var m meta
	return filesource.ParseMetadata(ref.Path, model.SessionKey{Agent: Agent, NativeID: id}, &m, func(r *assemble.Recorder) {
		if m.SessionID != id {
			r.Diagnose("meta", model.DiagnosticIdentityConflict, "session metadata names another session")
		} else if title := strings.TrimSpace(m.Title); title != "" {
			r.Title(title)
		}
	})
}
