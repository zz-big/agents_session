package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"asx/internal/model"
	"asx/internal/provider"
	"github.com/klauspost/compress/zstd"
)

func (p *Provider) DescribeProject(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	if own, ok := p.SourceFor(ref.Path); !ok || own != ref {
		return provider.SourceProject{}, fmt.Errorf("%w: unsupported Codex source", provider.ErrProjectUnknown)
	}
	if filepath.Clean(ref.Path) == p.index() {
		return provider.SourceProject{Kind: provider.ProjectMetadata}, nil
	}
	f, err := os.Open(ref.Path)
	if err != nil {
		return provider.SourceProject{}, fmt.Errorf("codex: project metadata: %w", err)
	}
	defer f.Close()
	var reader io.Reader = io.LimitReader(f, 1<<20)
	if strings.HasSuffix(ref.Path, ".zst") {
		decoder, err := zstd.NewReader(reader, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(128<<20))
		if err != nil {
			return provider.SourceProject{}, fmt.Errorf("codex: project decoder: %w", err)
		}
		defer decoder.Close()
		reader = decoder
	}
	var out provider.SourceProject
	fileID := rolloutID(ref.Path)
	err = provider.ProbeMetadata(ctx, reader, func(line []byte) (bool, error) {
		var r record
		if json.Unmarshal(line, &r) != nil || r.Type != "session_meta" {
			return false, nil
		}
		o := obj(r.Payload)
		id, cwd := str(o["id"]), str(o["cwd"])
		// Forked rollouts may start with copied parent headers. Never grant the
		// parent's project when the filename identifies a different session.
		if id == "" || (fileID != "" && id != fileID) {
			return false, nil
		}
		parent := str(obj(obj(obj(o["source"])["subagent"])["thread_spawn"])["parent_thread_id"])
		if parent == "" {
			parent = str(o["parent_thread_id"])
		}
		if cwd == "" && parent == "" {
			return false, nil
		}
		out = provider.SourceProject{Kind: provider.ProjectSession, Session: model.SessionKey{Agent: Agent, NativeID: id}, Cwd: cwd, ParentID: parent}
		return true, nil
	})
	if err != nil {
		return provider.SourceProject{}, fmt.Errorf("codex: project metadata: %w", err)
	}
	return out, nil
}
