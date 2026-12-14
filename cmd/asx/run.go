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
	"asx/internal/remote"
	"asx/internal/service"
	"asx/internal/store"
)

type dependencies struct {
	config       func() (config.Config, error)
	open         func(config.Config) (store.Reader, func() error, error)
	openProjects func(config.Config) (*service.Projects, func() error, error)
	openCapture  func(config.Config) (*service.Capture, func() error, error)
	detect       func(context.Context, config.Config) ([]app.AgentInfo, error)
	dial         func(host string) (service.MachineReader, error)
	stderr       io.Writer
	openServer   func(config.Config) (remoteServer, error)
	tick         time.Duration
	stat         func(string) (os.FileInfo, error)
	interrupt    func(context.Context) (context.Context, context.CancelFunc)
	location     *time.Location
	cwd          string
	cwdErr       error
}

func defaults() dependencies {
	return dependencies{config: config.Default, open: app.OpenReadOnly, openProjects: app.OpenProjects, openCapture: app.OpenCapture,
		detect: app.Detect, stat: os.Stat, interrupt: context.WithCancel, location: time.Local,
		dial: func(host string) (service.MachineReader, error) { return remote.Dial(host) }, openServer: openTailnetServer, tick: 2 * time.Second}
}

func listedMachines(cfg config.Config, d dependencies) *service.Machines {
	return service.NewMachines(cfg.DataDir, nil, d.dial)
}

func unreachableHint(err error) string { return problemHint(service.ProblemOf(err)) }

func problemHint(problem string) string {
	switch problem {
	case service.ProblemNoAnswer:
		return "is it awake, with remote access on in its asx app or asx remote serve running?\ntailscale status shows whether it is online\n"
	case service.ProblemNotServing:
		return "turn on remote access in its asx app settings, or run asx remote serve there\n"
	case service.ProblemNotFound:
		return notFoundHint
	}
	return ""
}

const notFoundHint = `check the name: tailscale status lists the machines this one can reach,
and the other machine shows its name in the asx app settings or asx remote serve
if this machine is not on Tailscale yet:
  install   https://tailscale.com/download   (Linux: curl -fsSL https://tailscale.com/install.sh | sh)
  sign in   tailscale up
`

func run(ctx context.Context, args []string, stdout, stderr io.Writer, deps dependencies) int {
	redactErrors := len(args) > 0 && args[0] == "read"
	fail := func(code int, err error) int {
		message := err.Error()
		if redactErrors {
			message, _ = redact.Apply(message)
		}
		fmt.Fprintln(stderr, "asx:", message)
		fmt.Fprint(stderr, unreachableHint(err))
		return code
	}
	if len(args) == 2 && args[0] == "help" {
		args = []string{args[1], "--help"}
	}
	if len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "-h" || args[0] == "help") {
		if _, err := io.WriteString(stdout, helpText()); err != nil {
			return fail(1, err)
		}
		return 0
	}
	options, fs, err := parseOptions(args[0], args[1:], deps.location)
	if errors.Is(err, flag.ErrHelp) {
		help := bufio.NewWriter(stdout)
		fs.SetOutput(help)
		cmd, _ := lookupCommand(args[0])
		fmt.Fprintln(help, "usage:")
		writeUsage(help, cmd)
		fmt.Fprintln(help, "flags:")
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
	deps.stderr = stderr
	err = options.run(ctx, out, cfg, options, deps)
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
