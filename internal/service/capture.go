package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"asx/internal/capture"
	"asx/internal/pathutil"
	"asx/internal/projects"
)

var ErrNoProjects = errors.New("service: no projects selected")

type ProjectSnapshot = projects.Snapshot

type Projects struct {
	scope *projects.Manager
}

func NewProjects(scope *projects.Manager) *Projects { return &Projects{scope: scope} }

func (p *Projects) Discover(ctx context.Context) (projects.Snapshot, error) {
	return p.scope.Refresh(ctx)
}

func (p *Projects) Selected() []string { return p.scope.Selected() }

type Capture struct {
	scope   *projects.Manager
	control *capture.Engine
	start   func()
}

func NewCapture(scope *projects.Manager, control *capture.Engine, start func()) *Capture {
	return &Capture{scope: scope, control: control, start: start}
}

func (c *Capture) Include(ctx context.Context, paths []string) (projects.Snapshot, error) {
	return selectProjects(ctx, c.scope, c.control, append(c.scope.Selected(), paths...))
}

func (c *Capture) Exclude(ctx context.Context, paths []string) (projects.Snapshot, error) {
	drop := make(map[string]string, len(paths))
	for _, p := range paths {
		drop[pathutil.Key(p)] = pathutil.Clean(p)
	}
	var keep []string
	for _, p := range c.scope.Selected() {
		if _, ok := drop[pathutil.Key(p)]; ok {
			delete(drop, pathutil.Key(p))
		} else {
			keep = append(keep, p)
		}
	}
	if len(drop) > 0 {
		missing := slices.Sorted(maps.Values(drop))
		return projects.Snapshot{}, fmt.Errorf("service: not selected: %s", strings.Join(missing, ", "))
	}
	return selectProjects(ctx, c.scope, c.control, keep)
}

func (c *Capture) UntilIdle(ctx context.Context) (capture.Status, error) {
	if len(c.scope.Selected()) == 0 {
		return capture.Status{}, ErrNoProjects
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	changes := c.control.Changes(ctx)
	c.start()
	for {
		s := c.control.Status()
		switch {
		case s.State == capture.StateError:
			return s, fmt.Errorf("service: capture stopped: %w", s.Err)
		case s.State == capture.StateIdle && s.PendingParses == 0 && s.LastReconcile != nil:
			return s, nil
		}
		select {
		case <-ctx.Done():
			return s, ctx.Err()
		case <-changes:
		}
	}
}

func (c *Capture) Status() capture.Status { return c.control.Status() }

func selectProjects(ctx context.Context, scope *projects.Manager, control *capture.Engine, paths []string) (projects.Snapshot, error) {
	snapshot, err := scope.Select(ctx, paths)
	if err != nil {
		return projects.Snapshot{}, err
	}
	control.ReconcileNow()
	return snapshot, nil
}
