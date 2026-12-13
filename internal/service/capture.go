package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"asx/internal/capture"
	"asx/internal/projects"
)

var ErrNoProjects = errors.New("service: no projects selected")

type Projects struct {
	scope *projects.Manager
}

func NewProjects(scope *projects.Manager) *Projects { return &Projects{scope: scope} }

func (p *Projects) Discover(ctx context.Context) (projects.Snapshot, error) {
	return p.scope.Refresh(ctx)
}

func (p *Projects) Selected() []string { return p.scope.Snapshot().Selected }

type Capture struct {
	desktop *Desktop
	start   func()
}

func NewCapture(d *Desktop, start func()) *Capture {
	return &Capture{desktop: d, start: start}
}

func (c *Capture) Include(ctx context.Context, paths []string) (projects.Snapshot, error) {
	return c.desktop.SelectProjects(ctx, append(c.desktop.scope.Snapshot().Selected, paths...))
}

func (c *Capture) Exclude(ctx context.Context, paths []string) (projects.Snapshot, error) {
	drop := make(map[string]bool, len(paths))
	for _, p := range paths {
		drop[filepath.Clean(p)] = true
	}
	var keep []string
	for _, p := range c.desktop.scope.Snapshot().Selected {
		if drop[p] {
			delete(drop, p)
		} else {
			keep = append(keep, p)
		}
	}
	if len(drop) > 0 {
		missing := make([]string, 0, len(drop))
		for p := range drop {
			missing = append(missing, p)
		}
		sort.Strings(missing)
		return projects.Snapshot{}, fmt.Errorf("service: not selected: %s", strings.Join(missing, ", "))
	}
	return c.desktop.SelectProjects(ctx, append([]string{}, keep...))
}

func (c *Capture) UntilIdle(ctx context.Context) (capture.Status, error) {
	if len(c.desktop.scope.Snapshot().Selected) == 0 {
		return capture.Status{}, ErrNoProjects
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	changes := c.desktop.control.Changes(ctx)
	c.start()
	for {
		s := c.desktop.control.Status()
		switch {
		case s.State == capture.StateError:
			return s, errors.New("service: capture stopped with an error")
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

func (c *Capture) Status() capture.Status { return c.desktop.control.Status() }
