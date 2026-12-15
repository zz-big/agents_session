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
	"asx/internal/readmodel"
	"asx/internal/remote"
	"asx/internal/service"
	"asx/internal/store"
)

type sourceError struct {
	Agent string `json:"agent"`
	Path  string `json:"path"`
	Error string `json:"error"`
}
type diagnostic struct {
	Agent   string     `json:"agent"`
	Path    string     `json:"path"`
	Key     string     `json:"key"`
	Code    string     `json:"code"`
	Message string     `json:"message"`
	At      *time.Time `json:"at"`
}
type counts struct {
	Sources           int `json:"sources"`
	SourcesWithErrors int `json:"sources_with_errors"`
	Sessions          int `json:"sessions"`
	Diagnostics       int `json:"diagnostics"`
}
type databaseFinding struct {
	Path     string  `json:"path"`
	Readable bool    `json:"readable"`
	Bytes    *int64  `json:"bytes"`
	Counts   *counts `json:"counts"`
	Error    *string `json:"error"`
}
type projectsFinding struct {
	Selected []string `json:"selected"`
	Error    *string  `json:"error"`
}
type statusView struct {
	DataDir      string          `json:"data_dir"`
	Projects     projectsFinding `json:"projects"`
	Agents       []app.AgentInfo `json:"agents"`
	Database     databaseFinding `json:"database"`
	Remote       remoteFinding   `json:"remote"`
	SourceErrors []sourceError   `json:"source_errors"`
	Diagnostics  []diagnostic    `json:"diagnostics"`
	Next         *string         `json:"next"`
}

type remoteFinding struct {
	Machines []string `json:"machines"`
	Serving  bool     `json:"serving"`
	Error    *string  `json:"error"`
}

func remoteStatus(cfg config.Config, _ dependencies) remoteFinding {
	var f remoteFinding
	hosts, err := remote.LoadMachines(cfg.DataDir)
	f.Machines = hosts
	if f.Machines == nil {
		f.Machines = []string{}
	}
	serving, servingErr := servingHere(cfg)
	f.Serving = serving
	if err = errors.Join(err, servingErr); err != nil {
		f.Error = errorText(err)
	}
	return f
}

func errorText(err error) *string {
	msg := err.Error()
	return &msg
}

type statusOptions struct {
	limit   int
	details bool
}

func bindStatus(fs *flag.FlagSet, o *statusOptions, c *common, _ *time.Location) func() error {
	limitFlag(fs, &o.limit, 20, "how many source errors and diagnostics to list with --details or --json")
	fs.BoolVar(&o.details, "details", false, "also print agent folders, unknown kinds, source errors and diagnostics")
	return func() error { return noArgs(c) }
}

func status(ctx context.Context, w io.Writer, cfg config.Config, c common, o statusOptions, d dependencies) error {
	v, err := collectStatus(ctx, cfg, o.limit, d)
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(w, v)
	}
	printStatus(w, v, o.details)
	return nil
}

func collectStatus(ctx context.Context, cfg config.Config, limit int, d dependencies) (statusView, error) {
	agents, err := d.detect(ctx, cfg)
	if err != nil {
		return statusView{}, err
	}
	v := statusView{DataDir: cfg.DataDir, Projects: projectsFinding{Selected: []string{}}, Agents: agents,
		Database: databaseFinding{Path: cfg.DBPath}, SourceErrors: []sourceError{}, Diagnostics: []diagnostic{}}
	if p, closeFn, err := d.openProjects(cfg); err != nil {
		v.Projects.Error = errorText(err)
	} else {
		v.Projects.Selected = append(v.Projects.Selected, p.Selected()...)
		if err := closeFn(); err != nil {
			return statusView{}, err
		}
	}
	s, closeFn, openErr := d.open(cfg)
	if openErr != nil {
		v.Database.Error = errorText(openErr)
	} else {
		readErr := statusData(ctx, s, cfg, limit, d, &v)
		if closeErr := closeFn(); closeErr != nil {
			return statusView{}, closeErr
		}
		if readErr != nil {
			v.Database.Error = errorText(readErr)
		} else {
			v.Database.Readable = true
		}
	}
	v.Remote = remoteStatus(cfg, d)
	return v, ctx.Err()
}

func printStatus(w io.Writer, v statusView, details bool) {
	fmt.Fprintf(w, "data_dir=%s\nprojects=%s", v.DataDir, strings.Join(v.Projects.Selected, ","))
	if len(v.Projects.Selected) == 0 {
		fmt.Fprintf(w, "none (%s projects add <dir>)", program)
	}
	if v.Projects.Error != nil {
		fmt.Fprint(w, " error=", *v.Projects.Error)
	}
	fmt.Fprintln(w)
	troubled := printHealth(w, v.Agents)
	fmt.Fprintf(w, "database=%s readable=%v bytes=%s", v.Database.Path, v.Database.Readable, display(v.Database.Bytes))
	if c := v.Database.Counts; c != nil {
		fmt.Fprintf(w, " sources=%d with_errors=%d sessions=%d diagnostics=%d", c.Sources, c.SourcesWithErrors, c.Sessions, c.Diagnostics)
	}
	if v.Database.Error != nil {
		fmt.Fprint(w, " error=", *v.Database.Error)
	}
	fmt.Fprintln(w)
	machines := "none"
	if len(v.Remote.Machines) > 0 {
		machines = strings.Join(v.Remote.Machines, ",")
	}
	fmt.Fprintf(w, "remote machines=%s serving=%v", machines, v.Remote.Serving)
	if v.Remote.Error != nil {
		fmt.Fprint(w, " error=", *v.Remote.Error)
	}
	fmt.Fprintln(w)
	if details {
		printDetails(w, v)
	} else if troubled {
		fmt.Fprintf(w, "what and where: %s status --details\n", program)
	}
}

func printHealth(w io.Writer, agents []app.AgentInfo) bool {
	troubled := false
	for _, a := range agents {
		state := "installed"
		switch {
		case a.Error != nil:
			state = "error=" + *a.Error
		case a.Health != nil && !a.Health.OK():
			state, troubled = trouble(*a.Health), true
		case !a.Installed:
			state = "not installed"
		case a.Health != nil:
			state = "ok"
		}
		fmt.Fprintf(w, "%-11s %s\n", a.Agent, state)
	}
	return troubled
}

func trouble(h service.AgentHealth) string {
	var parts []string
	if n := len(h.UnknownKinds); n > 0 {
		parts = append(parts, plural(n, "unknown kind"))
	}
	for _, c := range h.OtherDiagnostics {
		parts = append(parts, fmt.Sprintf("%d %s", c.Count, c.Code))
	}
	if h.SourcesFailed > 0 {
		parts = append(parts, plural(h.SourcesFailed, "unreadable source"))
	}
	if h.NewerVersion {
		parts = append(parts, fmt.Sprintf("version %s is newer than the verified %s", *h.Version, *h.VerifiedVersion))
	}
	return strings.Join(parts, ", ")
}

func plural(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func printDetails(w io.Writer, v statusView) {
	for _, a := range v.Agents {
		version := "unknown"
		if h := a.Health; h != nil {
			version = display(h.Version)
			if h.VerifiedVersion != nil {
				version += " verified=" + *h.VerifiedVersion
			}
		}
		fmt.Fprintf(w, "%s installed=%v version=%s path=%s model=%v tokens=%v git_branch=%v subagents=%v", a.Agent, a.Installed, version, a.DataDir, a.Capabilities.Model, a.Capabilities.Tokens, a.Capabilities.GitBranch, a.Capabilities.Subagents)
		if a.Error != nil {
			fmt.Fprint(w, " error=", *a.Error)
		}
		fmt.Fprintln(w)
	}
	for _, a := range v.Agents {
		if a.Health == nil {
			continue
		}
		for _, k := range a.Health.UnknownKinds {
			fmt.Fprintf(w, "unknown %s %s in %s\n", a.Agent, k.Kind, plural(k.Sources, "source"))
		}
	}
	for _, v := range v.SourceErrors {
		fmt.Fprintf(w, "source %s %s: %s\n", v.Agent, v.Path, clipLine(v.Error, 160))
	}
	for _, v := range v.Diagnostics {
		fmt.Fprintf(w, "diagnostic %s %s [%s] %s: %s\n", v.Agent, v.Path, v.Key, v.Code, clipLine(v.Message, 160))
	}
}
func statusData(ctx context.Context, s store.ReadOnly, cfg config.Config, limit int, d dependencies, v *statusView) error {
	info, err := d.stat(cfg.DBPath)
	if err != nil {
		return err
	}
	size := info.Size()
	v.Database.Bytes = &size
	c, err := s.Counts(ctx)
	if err != nil {
		return err
	}
	v.Database.Counts = &counts{Sources: c.Sources, SourcesWithErrors: c.SourcesWithErrors, Sessions: c.Sessions, Diagnostics: c.Diagnostics}
	health, err := app.Health(ctx, s)
	if err != nil {
		return err
	}
	for i, a := range v.Agents {
		if h, ok := health[a.Agent]; ok {
			v.Agents[i].Health = &h
		}
	}
	errs, err := s.SourceErrors(ctx, limit)
	if err != nil {
		return err
	}
	for _, e := range errs {
		v.SourceErrors = append(v.SourceErrors, sourceError{Agent: string(e.Ref.Agent), Path: e.Ref.Path, Error: e.Error})
	}
	diags, err := s.Diagnostics(ctx, limit)
	if err != nil {
		return err
	}
	for _, d := range diags {
		v.Diagnostics = append(v.Diagnostics, diagnostic{Agent: string(d.Source.Agent), Path: d.Source.Path, Key: d.Key, Code: string(d.Code), Message: d.Message, At: readmodel.UTC(&d.At)})
	}
	return nil
}
