package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"asx/internal/app"
	"asx/internal/config"
	"asx/internal/pathutil"
	"asx/internal/service"
)

type projectRow struct {
	Cwd       string   `json:"cwd"`
	Agents    []string `json:"agents"`
	Available bool     `json:"available"`
}
type projectIssue struct {
	Agent   string `json:"agent"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

func writableError(err error) error {
	if errors.Is(err, app.ErrInUse) {
		return fmt.Errorf("%w; quit the %s app or the running capture first", err, program)
	}
	return err
}

type projectsOptions struct{}

func bindProjects(_ *flag.FlagSet, _ *projectsOptions, c *common, _ *time.Location) func() error {
	return func() error {
		if len(c.args) > 0 && (c.args[0] != "add" && c.args[0] != "remove" || len(c.args) == 1) {
			return errors.New("expected projects, projects add <dir>... or projects remove <dir>...")
		}
		return nil
	}
}

func projectsCommand(ctx context.Context, w io.Writer, cfg config.Config, c common, _ projectsOptions, d dependencies) error {
	var snapshot service.ProjectSnapshot
	if len(c.args) == 0 {
		p, closeFn, err := d.openProjects(cfg)
		if err != nil {
			return err
		}
		snapshot, err = p.Discover(ctx)
		if err = errors.Join(err, closeFn()); err != nil {
			return err
		}
	} else {
		capture, closeFn, err := d.openCapture(cfg)
		if err != nil {
			return writableError(err)
		}
		dirs, err := absoluteDirs(c.args[1:], d)
		if err != nil {
			return errors.Join(err, closeFn())
		}
		change := capture.Include
		if c.args[0] == "remove" {
			change = capture.Exclude
		}
		snapshot, err = change(ctx, dirs)
		if err = errors.Join(err, closeFn()); err != nil {
			return err
		}
	}
	var rows []projectRow
	for _, v := range snapshot.Projects {
		names := make([]string, 0, len(v.Agents))
		for _, a := range v.Agents {
			names = append(names, string(a))
		}
		rows = append(rows, projectRow{Cwd: v.Cwd, Agents: names, Available: v.Available})
	}
	var issues []projectIssue
	for _, v := range snapshot.Issues {
		issues = append(issues, projectIssue{Agent: string(v.Agent), Path: v.Path, Message: v.Message})
	}
	if c.json {
		return writeJSON(w, struct {
			Projects []projectRow   `json:"projects"`
			Issues   []projectIssue `json:"issues"`
		}{append([]projectRow{}, rows...), append([]projectIssue{}, issues...)})
	}
	if len(rows) == 0 {
		fmt.Fprintf(w, "no projects selected; %s projects add <dir> selects one\n", program)
	}
	for _, r := range rows {
		agents := strings.Join(r.Agents, ",")
		if !r.Available {
			agents = "no sessions yet"
		}
		fmt.Fprintf(w, "%s  %s\n", r.Cwd, agents)
	}
	switch len(issues) {
	case 0:
	case 1:
		fmt.Fprintf(w, "1 source without a known project (%s projects --json lists them)\n", program)
	default:
		fmt.Fprintf(w, "%d sources without a known project (%s projects --json lists them)\n", len(issues), program)
	}
	return nil
}

func absoluteDirs(dirs []string, d dependencies) ([]string, error) {
	out := make([]string, len(dirs))
	for i, dir := range dirs {
		if pathutil.IsAbs(dir) {
			out[i] = dir
			continue
		}
		cwd, err := workingDirectory(d)
		if err != nil {
			return nil, err
		}
		out[i] = pathutil.Join(cwd, dir)
	}
	return out, nil
}

type captureOptions struct{ watch bool }

func bindCapture(fs *flag.FlagSet, o *captureOptions, c *common, _ *time.Location) func() error {
	fs.BoolVar(&o.watch, "watch", false, "keep capturing after the first pass until interrupted")
	return func() error { return noArgs(c) }
}

type agentProgress struct {
	Agent   string `json:"agent"`
	Sources int    `json:"sources"`
	Errors  int    `json:"errors"`
}

func captureCommand(ctx context.Context, w io.Writer, cfg config.Config, c common, o captureOptions, d dependencies) error {
	capture, closeFn, err := d.openCapture(cfg)
	if err != nil {
		return writableError(err)
	}
	err = runCapture(ctx, w, capture, c.json, o.watch, d)
	status := capture.Status()
	if err = errors.Join(err, closeFn()); err != nil {
		return err
	}
	rows := []agentProgress{}
	for _, a := range status.Agents {
		rows = append(rows, agentProgress{Agent: string(a.Agent), Sources: a.Sources, Errors: a.Errors})
	}
	if c.json {
		return writeJSON(w, struct {
			Agents []agentProgress `json:"agents"`
		}{rows})
	}
	for _, r := range rows {
		fmt.Fprintf(w, "%s sources=%d errors=%d\n", r.Agent, r.Sources, r.Errors)
	}
	return nil
}

func runCapture(ctx context.Context, w io.Writer, c *service.Capture, json, watch bool, d dependencies) error {
	if _, err := c.UntilIdle(ctx); err != nil {
		if errors.Is(err, service.ErrNoProjects) {
			return fmt.Errorf("%w; run %s projects add <dir> first", err, program)
		}
		return err
	}
	if !watch {
		return nil
	}
	if !json {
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
