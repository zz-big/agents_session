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

type command struct {
	name, usage string
	flags       func(fs *flag.FlagSet, o *options, v *flagValues)
	check       func(o *options, v *flagValues) error
	run         runFunc
}

var commands = []command{
	{"projects", "projects [add|remove <dir>...]  list selected projects or change what is captured", bindNothing, checkProjects, projectsCommand},
	{"capture", "capture [--watch]               capture selected projects until idle, or keep watching", bindCapture, checkNoArgs, captureCommand},
	{"list", "list sessions", bindPage, checkList, withSessions(list)},
	{"search", "search <text>", bindSearch, checkSearch, withSessions(search)},
	{"read", "read <ref>... [--tools] [--turn N --full]", bindRead, checkRead, withSessions(read)},
	{"stats", "aggregate known usage [--by agent|model|repo|day]", bindStats, checkStats, withSessions(stats)},
	{"export", "export <ref> [--format markdown|json]", bindExport, checkExport, withSessions(exportCommand)},
	{"status", "agents, database, selected projects and capture errors", bindStatus, checkNoArgs, status},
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
Use asx <command> --help for flags. Flags may follow positional arguments.
`

func helpText() string {
	var b strings.Builder
	b.WriteString("usage: asx <command> [flags]\n")
	for _, c := range commands {
		fmt.Fprintf(&b, "  %-10s %s\n", c.name, c.usage)
	}
	b.WriteString(helpFooter)
	return b.String()
}

func withSessions(f func(ctx context.Context, w io.Writer, s *service.Sessions, o options, d dependencies) error) runFunc {
	return func(ctx context.Context, w io.Writer, cfg config.Config, o options, d dependencies) error {
		s, closeFn, err := d.open(cfg)
		if err != nil {
			return err
		}
		return errors.Join(f(ctx, w, s, o, d), closeFn())
	}
}

func exportCommand(ctx context.Context, w io.Writer, s *service.Sessions, o options, _ dependencies) error {
	keys, err := resolve(ctx, s, o.args, o.filter)
	if err != nil {
		return err
	}
	return s.Export(ctx, w, keys[0], o.format)
}
