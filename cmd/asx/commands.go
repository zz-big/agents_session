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
	"asx/internal/store"
)

type usage struct{ syntax, what string }

type command struct {
	name  string
	usage []usage
	setup func(fs *flag.FlagSet, c *common, loc *time.Location) (check func() error, run runner)
}

var commands = []command{
	define("projects", []usage{{"projects [add|remove <dir>...]", "list selected projects or change what is captured"}}, bindProjects, projectsCommand),
	define("capture", []usage{{"capture [--watch]", "capture selected projects until idle, or keep watching"}}, bindCapture, captureCommand),
	define("list", []usage{{"list", "list sessions, newest first"}}, bindList, list),
	define("search", []usage{{"search <text>", "search messages"}}, bindSearch, search),
	define("read", []usage{{"read <ref>... [--tools] [--turn N --full]", "read sessions"}}, bindRead, read),
	define("stats", []usage{{"stats [--by agent|model|repo|day]", "aggregate known usage"}}, bindStats, stats),
	define("export", []usage{{"export <ref> [--format markdown|json]", "export one session"}}, bindExport, exportCommand),
	define("status", []usage{{"status", "agents, database, remote access, selected projects and capture errors"}}, bindStatus, status),
	define("remote", remoteUsage(), bindRemote, remoteCommand),
}

func writeUsage(b io.Writer, c command) {
	for _, u := range c.usage {
		fmt.Fprintf(b, "  %s %-42s %s\n", program, u.syntax, u.what)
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

func helpFooter() string {
	return `A <ref> is agent/ID as printed by list and search, or latest, latest~N (N-th before latest among main
sessions matching the filters). list and latest skip subagent sessions unless --subagents all or only.
Inside an agent, latest is usually its own session; latest~1 is the one before.
Start with: ` + program + ` projects add . && ` + program + ` capture && ` + program + ` list --here
Use ` + program + ` help <command> for its flags. Flags may follow positional arguments.
`
}

func helpText() string {
	var b strings.Builder
	b.WriteString("usage:\n")
	for _, c := range commands {
		writeUsage(&b, c)
	}
	writeUsage(&b, command{usage: []usage{{"--version", "print the version"}}})
	b.WriteString("\n" + helpFooter())
	return b.String()
}

type exportOptions struct {
	query
	format export.Format
}

func bindExport(fs *flag.FlagSet, o *exportOptions, c *common, loc *time.Location) func() error {
	o.query.bind(fs, "latest means the latest session under the current working directory")
	fs.Var(oneOf(&o.format, export.Markdown, export.Markdown, export.JSON), "format", "markdown or json")
	return func() error {
		if err := checkReferences(c, len(c.args) == 1); err != nil {
			return err
		}
		if c.json {
			if given(fs, "format") && o.format != export.JSON {
				return errors.New("--json conflicts with --format")
			}
			o.format = export.JSON
		}
		return o.query.parse(loc, true)
	}
}

func exportCommand(ctx context.Context, w io.Writer, cfg config.Config, c common, o exportOptions, d dependencies) error {
	return withReader(cfg, o.query, d, func(r store.Reader, filter store.SessionFilter) error {
		keys, err := place(ctx, r, filter, c.args)
		if err != nil {
			return err
		}
		return export.Write(ctx, w, r, keys[0], o.format)
	})
}
