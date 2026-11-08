package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"asx/internal/app"
	"asx/internal/config"
	"asx/internal/export"
	"asx/internal/service"
)

type statusView struct {
	DataDir           string  `json:"data_dir"`
	DatabasePath      string  `json:"database_path"`
	DatabaseBytes     int64   `json:"database_bytes"`
	Sources           int     `json:"sources"`
	SourcesWithErrors int     `json:"sources_with_errors"`
	Sessions          int     `json:"sessions"`
	Diagnostics       int     `json:"diagnostics"`
	Next              *string `json:"next"`
}

func status(ctx context.Context, w io.Writer, s *service.Sessions, cfg config.Config, o options, d dependencies) error {
	info, err := d.stat(cfg.DBPath)
	if err != nil {
		return err
	}
	// Counts reads neither cursors nor diagnostics, so status stays small
	// however much history the store holds.
	c, err := s.Counts(ctx)
	if err != nil {
		return err
	}
	v := statusView{DataDir: cfg.DataDir, DatabasePath: cfg.DBPath, DatabaseBytes: info.Size(),
		Sources: c.Sources, SourcesWithErrors: c.SourcesWithErrors, Sessions: c.Sessions, Diagnostics: c.Diagnostics}
	if o.json {
		return writeJSON(w, v)
	}
	fmt.Fprintf(w, "data_dir=%s\ndatabase=%s bytes=%d\nsources=%d with_errors=%d sessions=%d diagnostics=%d\n", v.DataDir, v.DatabasePath, v.DatabaseBytes, v.Sources, v.SourcesWithErrors, v.Sessions, v.Diagnostics)
	return nil
}

type sourceError struct {
	Agent string `json:"agent"`
	Path  string `json:"path"`
	Error string `json:"error"`
}
type diagnostic struct {
	Agent   string     `json:"agent"`
	Path    string     `json:"path"`
	Key     string     `json:"key"`
	Message string     `json:"message"`
	At      *time.Time `json:"at"`
}
type databaseFinding struct {
	Path     string  `json:"path"`
	Readable bool    `json:"readable"`
	Error    *string `json:"error"`
}
type doctorView struct {
	Agents       []app.AgentInfo `json:"agents"`
	Database     databaseFinding `json:"database"`
	SourceErrors []sourceError   `json:"source_errors"`
	Diagnostics  []diagnostic    `json:"diagnostics"`
	Next         *string         `json:"next"`
}

func doctor(ctx context.Context, w io.Writer, cfg config.Config, o options, d dependencies) error {
	agents, err := d.detect(ctx, cfg)
	if err != nil {
		return err
	}
	v := doctorView{Agents: agents, Database: databaseFinding{Path: cfg.DBPath}, SourceErrors: []sourceError{}, Diagnostics: []diagnostic{}}
	s, closeFn, openErr := d.open(cfg)
	if openErr != nil {
		msg := openErr.Error()
		v.Database.Error = &msg
	} else {
		readErr := doctorData(ctx, s, o, &v)
		closeErr := closeFn()
		if closeErr != nil {
			return closeErr
		}
		if readErr != nil {
			msg := readErr.Error()
			v.Database.Error = &msg
		} else {
			v.Database.Readable = true
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if o.json {
		return writeJSON(w, v)
	}
	for _, a := range v.Agents {
		fmt.Fprintf(w, "%s installed=%v version=%s path=%s model=%v tokens=%v git_branch=%v subagents=%v", a.Agent, a.Installed, display(a.Version), a.DataDir, a.Capabilities.Model, a.Capabilities.Tokens, a.Capabilities.GitBranch, a.Capabilities.Subagents)
		if a.Error != nil {
			fmt.Fprint(w, " error=", *a.Error)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "database=%s readable=%v", v.Database.Path, v.Database.Readable)
	if v.Database.Error != nil {
		fmt.Fprint(w, " error=", *v.Database.Error)
	}
	fmt.Fprintln(w)
	for _, v := range v.SourceErrors {
		fmt.Fprintf(w, "source %s %s: %s\n", v.Agent, v.Path, clipLine(v.Error, 160))
	}
	for _, v := range v.Diagnostics {
		fmt.Fprintf(w, "diagnostic %s %s [%s] %s\n", v.Agent, v.Path, v.Key, clipLine(v.Message, 160))
	}
	return nil
}
func doctorData(ctx context.Context, s *service.Sessions, o options, v *doctorView) error {
	errs, err := s.SourceErrors(ctx, o.limit)
	if err != nil {
		return err
	}
	for _, e := range errs {
		v.SourceErrors = append(v.SourceErrors, sourceError{Agent: string(e.Ref.Agent), Path: e.Ref.Path, Error: e.Error})
	}
	diags, err := s.Diagnostics(ctx, o.limit)
	if err != nil {
		return err
	}
	for _, d := range diags {
		v.Diagnostics = append(v.Diagnostics, diagnostic{Agent: string(d.Source.Agent), Path: d.Source.Path, Key: d.Key, Message: d.Message, At: export.UTC(&d.At)})
	}
	return nil
}
