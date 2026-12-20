package grokbuild

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/pathutil"
	"asx/internal/provider"
	"asx/internal/provider/assemble"
	"asx/internal/provider/filesource"
)

type meta struct {
	SessionID      string   `json:"sessionId"`
	Title          string   `json:"title"`
	WorkspacePaths []string `json:"workspacePaths"`
}

func (p *Provider) metaPath(id string) string { return filepath.Join(p.sessions, id, "meta.json") }

func (p *Provider) workspace(id string) (string, error) {
	file, err := os.Open(p.metaPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	const maxBytes = 1 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return "", err
	}
	var m meta
	if len(data) > maxBytes || json.Unmarshal(data, &m) != nil || m.SessionID != id {
		return "", fmt.Errorf("grokbuild: invalid session metadata: %w", provider.ErrBroken)
	}
	var cwd string
	for _, path := range m.WorkspacePaths {
		if !pathutil.IsAbs(path) {
			return "", fmt.Errorf("grokbuild: workspace path is not absolute: %w", provider.ErrProjectUnknown)
		}
		path = pathutil.Clean(path)
		if cwd != "" && cwd != path {
			return "", fmt.Errorf("grokbuild: multiple workspace paths: %w", provider.ErrProjectUnknown)
		}
		cwd = path
	}
	return cwd, nil
}

func (p *Provider) withWorkspaceStamp(u provider.Unit) provider.Unit {
	source, ok := p.transcript(u.Ref.Path)
	if !ok || source.parent != nil {
		return u
	}
	workspace, err := p.workspace(source.id)
	if err != nil {
		u.Fingerprint += model.Fingerprint(fmt.Sprintf("/workspace-error:%x", sha256.Sum256([]byte(err.Error()))))
	} else if workspace != "" {
		u.Fingerprint += model.Fingerprint(fmt.Sprintf("/workspace:%x", sha256.Sum256([]byte(workspace))))
	}
	return u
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
