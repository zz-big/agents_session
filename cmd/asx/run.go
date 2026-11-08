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
	config   func() (config.Config, error)
	open     func(config.Config) (*service.Sessions, func() error, error)
	detect   func(context.Context, config.Config) ([]app.AgentInfo, error)
	stat     func(string) (os.FileInfo, error)
	location *time.Location
	cwd      string
	cwdErr   error
}

func defaults() dependencies {
	return dependencies{config: config.Default, open: app.OpenReadOnly, detect: app.Detect, stat: os.Stat, location: time.Local}
}

const helpText = `usage: asx <command> [flags]
  read       read <agent/ID|latest|latest~N>... [--here] [--tools]
             inside an agent, latest is usually its own session; latest~1 is the one before
  list       list sessions
  search     search <text>
  show       show <agent> <session-id> [--turn N] [--full]
  stats      aggregate known usage [--by agent|model|repo|day]
  export     export <agent> <session-id> [--format markdown|json]
  status     inspect the derived database
  doctor     detect agents and report database problems
Use asx <command> --help for flags. Flags may follow positional arguments.
`

// run validates usage before accessing configuration or the database. Only
// main owns process exit and standard streams; every command writes to out.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, deps dependencies) int {
	// Usage failures always use the safe default. Only a successfully
	// parsed request may opt into raw runtime diagnostics.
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
		if deps.cwdErr != nil {
			return fail(1, deps.cwdErr)
		}
		if !filepath.IsAbs(deps.cwd) {
			return fail(1, errors.New("working directory is unavailable"))
		}
		cwd := filepath.Clean(deps.cwd)
		options.filter.CwdUnder = &cwd
	}
	cfg, err := deps.config()
	if err != nil {
		return fail(1, err)
	}
	out := bufio.NewWriter(stdout)
	var closeFn func() error
	if options.command == "doctor" {
		err = doctor(ctx, out, cfg, options, deps)
	} else {
		var sessions *service.Sessions
		sessions, closeFn, err = deps.open(cfg)
		if err == nil {
			err = execute(ctx, out, sessions, cfg, options, deps)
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
func execute(ctx context.Context, w io.Writer, s *service.Sessions, cfg config.Config, o options, d dependencies) error {
	switch o.command {
	case "read":
		return read(ctx, w, s, o)
	case "list":
		return list(ctx, w, s, o, d.location)
	case "search":
		return search(ctx, w, s, o)
	case "show":
		return show(ctx, w, s, o, d.location)
	case "stats":
		return stats(ctx, w, s, o, d.location)
	case "export":
		return s.Export(ctx, w, o.key(), o.format)
	case "status":
		return status(ctx, w, s, cfg, o, d)
	}
	return errors.New("unknown command")
}
