package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"asx/internal/app"
	"asx/internal/config"
	"asx/internal/model"
	"asx/internal/service"
)

type projectRow struct {
	Cwd       string   `json:"cwd"`
	Agents    []string `json:"agents"`
	Selected  bool     `json:"selected"`
	Available bool     `json:"available"`
}
type projectIssue struct {
	Agent   string `json:"agent"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

func writableError(err error) error {
	if errors.Is(err, app.ErrInUse) {
		return fmt.Errorf("%w; quit the asx app or the running capture first", err)
	}
	return err
}

func projectsCommand(ctx context.Context, w io.Writer, cfg config.Config, o options, d dependencies) error {
	var rows []projectRow
	var issues []projectIssue
	add := func(cwd string, agents []model.Agent, selected, available bool) {
		names := make([]string, 0, len(agents))
		for _, a := range agents {
			names = append(names, string(a))
		}
		rows = append(rows, projectRow{Cwd: cwd, Agents: names, Selected: selected, Available: available})
	}
	issue := func(agent model.Agent, path, message string) {
		issues = append(issues, projectIssue{Agent: string(agent), Path: path, Message: message})
	}
	if len(o.args) == 0 {
		p, err := d.openProjects(cfg)
		if err != nil {
			return err
		}
		snapshot, err := p.Discover(ctx)
		if err != nil {
			return err
		}
		for _, v := range snapshot.Projects {
			add(v.Cwd, v.Agents, v.Selected, v.Available)
		}
		for _, v := range snapshot.Issues {
			issue(v.Agent, v.Path, v.Message)
		}
	} else {
		c, closeFn, err := d.openCapture(cfg)
		if err != nil {
			return writableError(err)
		}
		change := c.Include
		if o.args[0] == "remove" {
			change = c.Exclude
		}
		snapshot, err := change(ctx, o.args[1:])
		if err = errors.Join(err, closeFn()); err != nil {
			return err
		}
		for _, v := range snapshot.Projects {
			add(v.Cwd, v.Agents, v.Selected, v.Available)
		}
		for _, v := range snapshot.Issues {
			issue(v.Agent, v.Path, v.Message)
		}
	}
	if o.json {
		return writeJSON(w, struct {
			Projects []projectRow   `json:"projects"`
			Issues   []projectIssue `json:"issues"`
		}{append([]projectRow{}, rows...), append([]projectIssue{}, issues...)})
	}
	changed := len(o.args) > 0
	selected := 0
	for _, r := range rows {
		mark := "-"
		if r.Selected {
			mark = "+"
			selected++
		} else if changed {
			continue
		}
		agents := strings.Join(r.Agents, ",")
		if !r.Available {
			agents = "no sessions found"
		}
		fmt.Fprintf(w, "%s %s  %s\n", mark, r.Cwd, agents)
	}
	if changed {
		fmt.Fprintf(w, "selected %d of %d candidate directories; asx projects lists all\n", selected, len(rows))
	}
	switch len(issues) {
	case 0:
	case 1:
		fmt.Fprintln(w, "1 source without a known project (asx projects --json lists them)")
	default:
		fmt.Fprintf(w, "%d sources without a known project (asx projects --json lists them)\n", len(issues))
	}
	return nil
}

type agentProgress struct {
	Agent   string `json:"agent"`
	Sources int    `json:"sources"`
	Errors  int    `json:"errors"`
}

func captureCommand(ctx context.Context, w io.Writer, cfg config.Config, o options, d dependencies) error {
	c, closeFn, err := d.openCapture(cfg)
	if err != nil {
		return writableError(err)
	}
	err = runCapture(ctx, w, c, o, d)
	status := c.Status()
	if err = errors.Join(err, closeFn()); err != nil {
		return err
	}
	rows := []agentProgress{}
	for _, a := range status.Agents {
		rows = append(rows, agentProgress{Agent: string(a.Agent), Sources: a.Sources, Errors: a.Errors})
	}
	if o.json {
		return writeJSON(w, struct {
			Agents []agentProgress `json:"agents"`
		}{rows})
	}
	for _, r := range rows {
		fmt.Fprintf(w, "%s sources=%d errors=%d\n", r.Agent, r.Sources, r.Errors)
	}
	return nil
}

func runCapture(ctx context.Context, w io.Writer, c *service.Capture, o options, d dependencies) error {
	if _, err := c.UntilIdle(ctx); err != nil {
		if errors.Is(err, service.ErrNoProjects) {
			return fmt.Errorf("%w; run asx projects add <dir> first", err)
		}
		return err
	}
	if !o.watch {
		return nil
	}
	if !o.json {
		if _, err := io.WriteString(w, "captured; watching, press Ctrl-C to stop\n"); err != nil {
			return err
		}
		if err := flushOf(w)(); err != nil {
			return err
		}
	}
	watching, stop := d.interrupt(ctx)
	defer stop()
	<-watching.Done()
	return ctx.Err()
}
