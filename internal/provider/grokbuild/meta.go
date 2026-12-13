package grokbuild

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"asx/internal/model"
	"asx/internal/provider"
)

const maxMetaBytes = 1 << 20

type meta struct {
	SessionID   string `json:"sessionId"`
	Title       string `json:"title"`
	UpdatedAtMs int64  `json:"updatedAtMs"`
}

func (p *Provider) metaRef(ref model.SourceRef) (string, bool) {
	if kind, ok := p.native.KindOf(ref); !ok || kind != metaSource {
		return "", false
	}
	rel, err := filepath.Rel(p.sessions, ref.Path)
	if err != nil {
		return "", false
	}
	return metaFrom(rel)
}

func (p *Provider) parseMeta(ctx context.Context, ref model.SourceRef, id string) (provider.ParseResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.ParseResult{}, err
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
	var b model.Batch
	var m meta
	switch {
	case len(data) > maxMetaBytes:
		b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: "meta", Code: model.DiagnosticBadRecord, Message: fmt.Sprintf("session metadata exceeds %d bytes", maxMetaBytes)})
	case json.Unmarshal(data, &m) != nil:
		b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: "meta", Code: model.DiagnosticBadRecord, Message: "session metadata is not JSON"})
	case m.SessionID != id:
		b.Diagnostics = append(b.Diagnostics, model.Diagnostic{Source: ref, Key: "meta", Code: model.DiagnosticIdentityConflict, Message: "session metadata names another session"})
	case strings.TrimSpace(m.Title) != "":
		var at *time.Time
		if m.UpdatedAtMs > 0 {
			at = new(time.UnixMilli(m.UpdatedAtMs).UTC())
		}
		b.Titles = append(b.Titles, model.SessionTitle{Session: model.SessionKey{Agent: Agent, NativeID: id}, Title: strings.TrimSpace(m.Title), UpdatedAt: at})
	}
	return provider.ParseResult{Batch: b}, nil
}
