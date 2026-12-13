package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"asx/internal/app"
	"asx/internal/config"
	"asx/internal/redact"
	"asx/internal/service"
)

type dependencies struct {
	config       func() (config.Config, error)
	open         func(config.Config) (*service.Sessions, func() error, error)
	openProjects func(config.Config) (*service.Projects, error)
	openCapture  func(config.Config) (*service.Capture, func() error, error)
	detect       func(context.Context, config.Config) ([]app.AgentInfo, error)
	stat         func(string) (os.FileInfo, error)
	interrupt    func(context.Context) (context.Context, context.CancelFunc)
	location     *time.Location
	cwd          string
	cwdErr       error
}

func defaults() dependencies {
	return dependencies{config: config.Default, open: app.OpenReadOnly, openProjects: app.OpenProjects, openCapture: app.OpenCapture,
		detect: app.Detect, stat: os.Stat, interrupt: context.WithCancel, location: time.Local}
}

const helpText = `usage: asx <command> [flags]
  projects   projects [add|remove <dir>...]  list candidate directories or change what is captured
  capture    capture [--watch]               capture selected projects until idle, or keep watching
  list       list sessions
  search     search <text>
  read       read <ref>... [--tools] [--turn N --full]
  stats      aggregate known usage [--by agent|model|repo|day]
  export     export <ref> [--format markdown|json]
  status     agents, database, selected projects and capture errors
A <ref> is agent/ID as printed by list and search, or latest, latest~N (N-th before latest among main
sessions matching the filters; --subagents all or only to include subagents).
Inside an agent, latest is usually its own session; latest~1 is the one before.
Start with: asx projects add . && asx capture && asx list --here
Use asx <command> --help for flags. Flags may follow positional arguments.
`

func run(ctx context.Context, args []string, stdout, stderr io.Writer, deps dependencies) int {
	redactErrors := len(args) > 0 && args[0] == "read"
	fail := func(code int, err error) int {
		message := err.Error()
		if redactErrors {
			message, _ = redact.Apply(message)
		}
		fmt.Fprintln(stderr, "asx:", message)
		return code
	}
	if len(args) == 0 {
		return fail(2, errors.New("missing command; use --help"))
	}
	if args[0] == "--help" || args[0] == "-h" {
		if _, err := io.WriteString(stdout, helpText); err != nil {
			return fail(1, err)
		}
		return 0
	}
	options, fs, err := parseOptions(args[0], args[1:], deps.location)
	if errors.Is(err, flag.ErrHelp) {
		help := bufio.NewWriter(stdout)
		fs.SetOutput(help)
		fmt.Fprintf(help, "usage: asx %s [flags]\n", args[0])
		fs.PrintDefaults()
		if err := help.Flush(); err != nil {
			return fail(1, err)
		}
		return 0
	}
	if err != nil {
		if redactErrors {
			err = redactUsageError(err, args[1:])
		}
		return fail(2, err)
	}
	redactErrors = options.command == "read" && !options.readOptions.Raw
	if err := ctx.Err(); err != nil {
		return fail(1, err)
	}
	if options.here {
		cwd, err := workingDirectory(deps)
		if err != nil {
			return fail(1, err)
		}
		options.filter.CwdUnder = &cwd
	}
	if options.command == "projects" && len(options.args) > 0 {
		for i, dir := range options.args[1:] {
			if filepath.IsAbs(dir) {
				continue
			}
			cwd, err := workingDirectory(deps)
			if err != nil {
				return fail(1, err)
			}
			options.args[i+1] = filepath.Join(cwd, dir)
		}
	}
	cfg, err := deps.config()
	if err != nil {
		return fail(1, err)
	}
	out := bufio.NewWriter(stdout)
	var closeFn func() error
	switch options.command {
	case "status":
		err = status(ctx, out, cfg, options, deps)
	case "projects":
		err = projectsCommand(ctx, out, cfg, options, deps)
	case "capture":
		err = captureCommand(ctx, out, cfg, options, deps)
	default:
		var sessions *service.Sessions
		sessions, closeFn, err = deps.open(cfg)
		if err == nil {
			err = execute(ctx, out, sessions, options, deps)
		}
	}
	if closeFn != nil {
		err = errors.Join(err, closeFn())
	}
	err = errors.Join(err, out.Flush())
	err = errors.Join(err, ctx.Err())
	if err != nil {
		return fail(1, err)
	}
	return 0
}

func workingDirectory(d dependencies) (string, error) {
	if d.cwdErr != nil {
		return "", d.cwdErr
	}
	if !filepath.IsAbs(d.cwd) {
		return "", errors.New("working directory is unavailable")
	}
	return filepath.Clean(d.cwd), nil
}

func execute(ctx context.Context, w io.Writer, s *service.Sessions, o options, d dependencies) error {
	switch o.command {
	case "read":
		return read(ctx, w, s, o)
	case "list":
		return list(ctx, w, s, o, d.location)
	case "search":
		return search(ctx, w, s, o)
	case "stats":
		return stats(ctx, w, s, o, d.location)
	case "export":
		keys, err := resolve(ctx, s, o.args, o.filter)
		if err != nil {
			return err
		}
		return s.Export(ctx, w, keys[0], o.format)
	}
	return errors.New("unknown command")
}
