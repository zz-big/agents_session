package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"asx/internal/config"
	"asx/internal/service"
)

type runFunc func(ctx context.Context, w io.Writer, cfg config.Config, o options, d dependencies) error

type usage struct{ syntax, what string }

type command struct {
	name  string
	usage []usage
	flags func(fs *flag.FlagSet, o *options, v *flagValues)
	check func(o *options, v *flagValues) error
	run   runFunc
}

var commands = []command{
	{"projects", []usage{{"projects [add|remove <dir>...]", "list selected projects or change what is captured"}}, bindNothing, checkProjects, projectsCommand},
	{"capture", []usage{{"capture [--watch]", "capture selected projects until idle, or keep watching"}}, bindCapture, checkNoArgs, captureCommand},
	{"list", []usage{{"list", "list sessions, newest first"}}, bindList, checkList, withSessions(list)},
	{"search", []usage{{"search <text>", "search messages"}}, bindSearch, checkSearch, withSessions(search)},
	{"read", []usage{{"read <ref>... [--tools] [--turn N --full]", "read sessions"}}, bindRead, checkRead, withSessions(read)},
	{"stats", []usage{{"stats [--by agent|model|repo|day]", "aggregate known usage"}}, bindStats, checkStats, withSessions(stats)},
	{"export", []usage{{"export <ref> [--format markdown|json]", "export one session"}}, bindExport, checkExport, withSessions(exportCommand)},
	{"status", []usage{{"status", "agents, database, remote access, selected projects and capture errors"}}, bindStatus, checkNoArgs, status},
	{"remote", []usage{
		{"remote [use <host>|off]", "show, set or clear the machine that queries go to"},
		{"remote serve [off]", "let your other devices query this machine over Tailscale, or stop that"},
		{"remote devices", "list devices that connected to this machine"},
		{"remote allow|block <id>", "let a device in or keep it out"},
	}, bindNothing, checkRemote, remoteCommand},
}

func writeUsage(b io.Writer, c command) {
	for _, u := range c.usage {
		fmt.Fprintf(b, "  asx %-42s %s\n", u.syntax, u.what)
	}
}

func lookupCommand(name string) (command, bool) {
	for _, c := range commands {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

const helpFooter = `A <ref> is agent/ID as printed by list and search, or latest, latest~N (N-th before latest among main
sessions matching the filters). list and latest skip subagent sessions unless --subagents all or only.
Inside an agent, latest is usually its own session; latest~1 is the one before.
Start with: asx projects add . && asx capture && asx list --here
Use asx help <command> for its flags. Flags may follow positional arguments.
`

func helpText() string {
	var b strings.Builder
	b.WriteString("usage:\n")
	for _, c := range commands {
		writeUsage(&b, c)
	}
	b.WriteString("\n" + helpFooter)
	return b.String()
}

func withSessions(f func(ctx context.Context, w io.Writer, s *service.Sessions, o options, d dependencies) error) runFunc {
	return func(ctx context.Context, w io.Writer, cfg config.Config, o options, d dependencies) error {
		s, closeFn, err := openSessions(cfg, o, d)
		if err != nil {
			return err
		}
		return errors.Join(f(ctx, w, s, o, d), closeFn())
	}
}

func openSessions(cfg config.Config, o options, d dependencies) (*service.Sessions, func() error, error) {
	if o.local && o.remote != "" {
		return nil, nil, errors.New("--local and --remote exclude each other")
	}
	host := o.remote
	if host == "" && !o.local {
		var err error
		if host, err = d.target(cfg.DataDir); err != nil {
			return nil, nil, err
		}
	}
	if host == "" {
		return d.open(cfg)
	}
	if o.here {
		return nil, nil, fmt.Errorf("--here is a folder on this machine, not on %s; use --repo, or add --local", host)
	}
	r, err := d.dial(host)
	if err != nil {
		return nil, nil, err
	}
	return service.NewSessions(r), func() error { return nil }, nil
}

func exportCommand(ctx context.Context, w io.Writer, s *service.Sessions, o options, _ dependencies) error {
	keys, err := resolve(ctx, s, o.args, o.filter)
	if err != nil {
		return err
	}
	return s.Export(ctx, w, keys[0], o.format)
}
