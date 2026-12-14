package grokbuild

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
)

const maxMetaBytes = 1 << 20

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
	f, err := os.Open(ref.Path)
	if err != nil {
		return provider.ParseResult{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxMetaBytes+1))
	if err != nil {
		return provider.ParseResult{}, err
	}
	r := assemble.NewRecorder(model.SessionKey{Agent: Agent, NativeID: id})
	var m meta
	switch {
	case len(data) > maxMetaBytes:
		r.Diagnose("meta", model.DiagnosticBadRecord, fmt.Sprintf("session metadata exceeds %d bytes", maxMetaBytes))
	case json.Unmarshal(data, &m) != nil:
		r.Diagnose("meta", model.DiagnosticBadRecord, "session metadata is not JSON")
	case m.SessionID != id:
		r.Diagnose("meta", model.DiagnosticIdentityConflict, "session metadata names another session")
	case strings.TrimSpace(m.Title) != "":
		r.Title(strings.TrimSpace(m.Title))
	}
	return provider.ParseResult{Batch: r.Flush()}, nil
}
