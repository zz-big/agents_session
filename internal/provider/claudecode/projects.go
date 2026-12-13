package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"asx/internal/model"
	"asx/internal/provider"
)

func (p *Provider) DescribeProject(ctx context.Context, ref model.SourceRef) (provider.SourceProject, error) {
	source, ok := p.transcript(ref.Path)
	if !ok || source.ref != ref {
		return provider.SourceProject{}, fmt.Errorf("%w: unsupported Claude source", provider.ErrProjectUnknown)
	}
	cwd, err := projectCwd(ctx, ref.Path, source.parent != nil)
	if err != nil && errors.Is(err, provider.ErrProjectUnknown) && source.parent != nil {
		return provider.SourceProject{Kind: provider.ProjectSession, Session: model.SessionKey{Agent: Agent, NativeID: source.id}, ParentID: *source.parent}, nil
	}
	if err != nil {
		return provider.SourceProject{}, fmt.Errorf("claudecode: project metadata: %w", err)
	}
	return provider.SourceProject{Kind: provider.ProjectSession, Session: model.SessionKey{Agent: Agent, NativeID: source.id}, Cwd: cwd}, nil
}
func projectCwd(ctx context.Context, path string, child bool) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var cwd string
	err = provider.ProbeMetadata(ctx, f, func(line []byte) (bool, error) {
		var r struct {
			Cwd         string          `json:"cwd"`
			Type        string          `json:"type"`
			IsSidechain bool            `json:"isSidechain"`
			Attachment  json.RawMessage `json:"attachment"`
		}
		if json.Unmarshal(line, &r) != nil || r.Cwd == "" || (r.IsSidechain && !child) {
			return false, nil
		}
		switch r.Type {
		case "user", "assistant", "system", "custom-title":
		case "attachment":
			if len(r.Attachment) == 0 || string(r.Attachment) == "null" {
				return false, nil
			}
		default:
			return false, nil
		}
		cwd = r.Cwd
		return true, nil
	})
	return cwd, err
}
