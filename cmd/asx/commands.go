package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"asx/internal/config"
	"asx/internal/export"
	"asx/internal/service"
)

type usage struct{ syntax, what string }

type command struct {
	name  string
	usage []usage
	setup func(fs *flag.FlagSet, c *common, loc *time.Location) (check func() error, done func() parsed)
}

var commands = []command{
	define("projects", []usage{{"projects [add|remove <dir>...]", "list selected projects or change what is captured"}}, bindProjects, projectsCommand),
	define("capture", []usage{{"capture [--watch]", "capture selected projects until idle, or keep watching"}}, bindCapture, captureCommand),
	define("list", []usage{{"list [--all]", "list sessions, newest first"}}, bindList, list),
	define("search", []usage{{"search <text> [--all]", "search messages"}}, bindSearch, search),
	define("read", []usage{{"read <ref>... [--tools] [--turn N --full]", "read sessions"}}, bindRead, read),
	define("stats", []usage{{"stats [--by agent|model|repo|day]", "aggregate known usage"}}, bindStats, stats),
	define("export", []usage{{"export <ref> [--format markdown|json]", "export one session"}}, bindExport, exportCommand),
	define("status", []usage{{"status", "agents, database, remote access, selected projects and capture errors"}}, bindStatus, status),
	define("remote", remoteUsage(), bindRemote, remoteCommand),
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

type exportOptions struct {
	query
	format export.Format
}

func bindExport(fs *flag.FlagSet, o *exportOptions, c *common, loc *time.Location) func() error {
	o.query.bind(fs, "latest means the latest session under the current working directory", "latest counts across this machine and every machine from asx remote")
	format := fs.String("format", "markdown", "markdown or json")
	return func() error {
		if err := checkReferences(c, len(c.args) == 1); err != nil {
			return err
		}
		if err := o.query.parse(loc, true); err != nil {
			return err
		}
		if c.json {
			if given(fs, "format") && *format != "json" {
				return errors.New("--json conflicts with --format")
			}
			*format = "json"
		}
		o.format = export.Format(*format)
		if o.format != export.JSON && o.format != export.Markdown {
			return errors.New("format must be markdown or json")
		}
		return nil
	}
}

func exportCommand(ctx context.Context, w io.Writer, cfg config.Config, c common, o exportOptions, d dependencies) error {
	return withMachines(cfg, o.query, d, func(m opened) error {
		placed, err := place(ctx, m, c.args, d)
		if err != nil {
			return err
		}
		return service.ExportEverywhere(ctx, w, placed.Machines, placed.Sessions[0], o.format)
	})
}
