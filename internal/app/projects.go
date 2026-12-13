package app

import (
	"context"
	"path/filepath"

	"asx/internal/capture"
	"asx/internal/model"
	"asx/internal/projects"
	"asx/internal/service"
	"asx/internal/store"
)

// ProjectService exposes only project operations, not the manager's capture
// leases, filesystem or synchronization primitives.
type ProjectService struct {
	scope    *projects.Manager
	engine   *capture.Engine
	sessions *service.Sessions
}

func (s *ProjectService) List(ctx context.Context) (projects.Snapshot, error) {
	snapshot, err := s.scope.Refresh(ctx)
	if err != nil {
		return projects.Snapshot{}, err
	}
	failures, err := s.sessions.SourceErrors(ctx, 100)
	if err != nil {
		if ctx.Err() != nil {
			return projects.Snapshot{}, ctx.Err()
		}
		snapshot.Issues = append(snapshot.Issues, projects.Issue{Message: "projects: read capture errors: " + err.Error()})
	} else {
		for _, failure := range failures {
			snapshot.Issues = append(snapshot.Issues, projects.Issue{Agent: failure.Ref.Agent, Path: failure.Ref.Path, Message: failure.Error})
		}
	}
	return snapshot, nil
}
func (s *ProjectService) Select(ctx context.Context, paths []string) (projects.Snapshot, error) {
	snapshot, err := s.scope.Select(ctx, paths)
	if err != nil {
		return projects.Snapshot{}, err
	}
	if len(snapshot.Selected) > 0 {
		s.engine.Resume()
	} else {
		s.engine.ReconcileNow()
	}
	return snapshot, nil
}

type CapturedSession struct {
	Agent    model.Agent `json:"agent"`
	NativeID string      `json:"nativeId"`
	Title    *string     `json:"title"`
	Cwd      string      `json:"cwd"`
}
type CapturedSessionPage struct {
	Sessions []CapturedSession `json:"sessions"`
	Next     string            `json:"next"`
}

// Sessions is a bounded, globally paged projection for the selected project
// catalog. It does not claim a new exact-directory store paging contract.
func (s *ProjectService) Sessions(ctx context.Context, cursor string) (CapturedSessionPage, error) {
	page, err := s.sessions.List(ctx, store.SessionQuery{Limit: 100, Cursor: cursor})
	if err != nil {
		return CapturedSessionPage{}, err
	}
	keys := make([]model.SessionKey, 0, len(page.Sessions))
	for _, row := range page.Sessions {
		keys = append(keys, row.Session.Key)
	}
	owners := s.scope.Locate(keys)
	selected := make(map[string]bool)
	for _, path := range s.scope.Snapshot().Selected {
		selected[path] = true
	}
	out := CapturedSessionPage{Sessions: []CapturedSession{}, Next: page.Next}
	for _, row := range page.Sessions {
		cwd := owners[row.Session.Key]
		if cwd == "" && row.Session.Cwd != nil {
			candidate := filepath.Clean(*row.Session.Cwd)
			if selected[candidate] {
				cwd = candidate
			}
		}
		if cwd != "" && selected[cwd] {
			out.Sessions = append(out.Sessions, CapturedSession{row.Session.Key.Agent, row.Session.Key.NativeID, row.Title, cwd})
		}
	}
	return out, nil
}
