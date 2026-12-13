package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"asx/internal/model"
	"asx/internal/provider"
	"asx/internal/provider/linefile"
)

func (p *Provider) DescribeProject(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if own, ok := p.SourceFor(ref.Path); !ok || own != ref {
		return provider.SourceProject{}, fmt.Errorf("%w: unsupported Codex source", provider.ErrProjectUnknown)
	}
	if filepath.Clean(ref.Path) == p.index() {
		return provider.SourceProject{Kind: provider.ProjectMetadata}, nil
	}
	var out provider.SourceProject
	fileID := rolloutID(ref.Path)
	err := linefile.Probe(ctx, ref.Path, decoder(ref.Path), func(line []byte) (bool, error) {
		var r record
		if json.Unmarshal(line, &r) != nil || r.Type != "session_meta" {
			return false, nil
		}
		o := obj(r.Payload)
		id := str(o["id"])
		own := fileID == "" || id == fileID
		if id == "" || (!own && out.Session.NativeID != "") {
			return false, nil
		}
		key := id
		if fileID != "" {
			key = fileID
		}
		parent := str(obj(obj(obj(o["source"])["subagent"])["thread_spawn"])["parent_thread_id"])
		if parent == "" {
			parent = str(o["parent_thread_id"])
		}
		out = provider.SourceProject{Kind: provider.ProjectSession, Session: model.SessionKey{Agent: Agent, NativeID: key}, Cwd: str(o["cwd"]), ParentID: parent}
		return own, nil
	})
	if errors.Is(err, provider.ErrProjectUnknown) && out.Session.NativeID != "" {
		err = nil
	}
	if err == nil && out.Cwd == "" && out.ParentID == "" {
		err = fmt.Errorf("%w: header has no cwd or parent", provider.ErrProjectUnknown)
	}
	if err != nil {
		return provider.SourceProject{}, fmt.Errorf("codex: project metadata: %w", err)
	}
	return out, nil
}
