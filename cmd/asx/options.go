package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"asx/internal/export"
	"asx/internal/readview"
	"asx/internal/store"
)

type stringsFlag []string

func (s *stringsFlag) String() string { return strings.Join(*s, ",") }
func (s *stringsFlag) Set(v string) error {
	if v == "" {
		return errors.New("empty filter value")
	}
	*s = append(*s, v)
	return nil
}

type options struct {
	command     string
	args        []string
	rawArgs     []string
	json, full  bool
	limit, turn int
	before      int
	cursor      string
	filter      store.SessionFilter
	fields      []store.SearchField
	sort        store.SearchSort
	group       store.StatsGroup
	format      export.Format
	here, watch bool
	raw         bool
	readOptions readview.Options
}

func parseOptions(command string, args []string, loc *time.Location) (options, *flag.FlagSet, error) {
	o := options{command: command, rawArgs: append([]string(nil), args...), turn: -1, before: -1}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	switch command {
	case "projects", "capture", "list", "search", "stats", "export", "status", "read":
	default:
		return o, fs, fmt.Errorf("unknown command %q", command)
	}
	fs.BoolVar(&o.json, "json", false, "print one JSON document")
	var filters filterOptions
	var fields, sort, group, format string
	var replies string
	if command == "read" || command == "list" || command == "search" || command == "stats" || command == "export" {
		fs.BoolVar(&o.here, "here", false, "sessions under the current working directory (resolves latest for read and export)")
	}
	if command == "capture" {
		fs.BoolVar(&o.watch, "watch", false, "keep capturing after the first pass until interrupted")
	}
	if command == "read" {
		fs.BoolVar(&o.readOptions.Raw, "raw", false, "disable redaction")
		fs.BoolVar(&o.readOptions.Tools, "tools", false, "include tool calls, never tool result bodies")
		fs.StringVar(&replies, "replies", "final", "final or all")
		fs.IntVar(&o.readOptions.ItemBytes, "item-bytes", readview.DefaultItemBytes, "body byte limit per item")
		fs.IntVar(&o.readOptions.SessionBytes, "session-bytes", readview.DefaultSessionBytes, fmt.Sprintf("body bytes plus %d per turn", readview.TurnCost))
	}
	if command == "list" || command == "search" || command == "stats" || command == "read" || command == "export" {
		filters.bind(fs)
	}
	if command == "list" || command == "search" || command == "status" {
		limit := store.DefaultPageSize
		if command == "status" {
			limit = 20
		}
		fs.IntVar(&o.limit, "limit", limit, "page size; for status, how many source errors and diagnostics to list")
	}
	if command == "list" || command == "search" {
		fs.StringVar(&o.cursor, "cursor", "", "cursor returned by the same query")
	}
	if command == "search" {
		fs.BoolVar(&o.raw, "raw", false, "disable snippet redaction")
		fs.StringVar(&fields, "fields", "", "comma-separated search fields")
		fs.StringVar(&sort, "sort", "time", "time or relevance")
	}
	if command == "read" {
		fs.BoolVar(&o.full, "full", false, "show stored reasoning and tool result bodies")
		fs.IntVar(&o.turn, "turn", -1, "one turn sequence")
		fs.IntVar(&o.before, "before", -1, "only turns before this sequence; the window ends there")
	}
	if command == "stats" {
		fs.StringVar(&group, "by", "agent", "agent, model, repo or day")
	}
	if command == "export" {
		fs.StringVar(&format, "format", "markdown", "markdown or json")
	}
	ordered, err := orderFlags(fs, args)
	if err != nil {
		return o, fs, err
	}
	if err = fs.Parse(ordered); err != nil {
		return o, fs, err
	}
	o.args = fs.Args()
	switch command {
	case "list", "stats", "status", "capture":
		if len(o.args) != 0 {
			return o, fs, errors.New("unexpected positional arguments")
		}
	case "projects":
		if len(o.args) > 0 && (o.args[0] != "add" && o.args[0] != "remove" || len(o.args) == 1) {
			return o, fs, errors.New("expected projects, projects add <dir>... or projects remove <dir>...")
		}
	case "read", "export":
		if len(o.args) == 0 || command == "export" && len(o.args) != 1 {
			return o, fs, fmt.Errorf("%s requires agent/ID or latest[~N]", command)
		}
		for _, ref := range o.args {
			if err := checkReference(ref); err != nil {
				return o, fs, err
			}
		}
	case "search":
		if len(o.args) == 0 {
			return o, fs, errors.New("search requires text")
		}
	}
	turnSet, beforeSet, formatSet := false, false, false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "turn" {
			turnSet = true
		}
		if f.Name == "before" {
			beforeSet = true
		}
		if f.Name == "format" {
			formatSet = true
		}
	})
	if turnSet && o.turn < 0 {
		return o, fs, errors.New("turn must be non-negative")
	}
	if beforeSet && o.before < 0 {
		return o, fs, errors.New("before must be non-negative")
	}
	if turnSet && beforeSet {
		return o, fs, errors.New("--turn and --before cannot be combined")
	}
	o.limit = store.PageSize(o.limit)
	o.filter, err = filters.query(loc)
	if err != nil {
		return o, fs, err
	}
	if (command == "list" || command == "read" || command == "export") && filters.subagents == "" {
		mainOnly := false
		o.filter.Subagent = &mainOnly
	}

	if command == "search" {
		o.sort = store.SearchSort(sort)
		if o.sort != store.SortTime && o.sort != store.SortRelevance {
			return o, fs, errors.New("sort must be time or relevance")
		}
		if fields != "" {
			for _, s := range strings.Split(fields, ",") {
				f := store.SearchField(strings.TrimSpace(s))
				if len(store.KindsOf(f)) == 0 && f != store.FieldTitle {
					return o, fs, fmt.Errorf("unknown search field %q", s)
				}
				o.fields = append(o.fields, f)
			}
		}
	}
	if command == "stats" {
		o.group = store.StatsGroup(group)
		switch o.group {
		case store.GroupAgent, store.GroupModel, store.GroupRepo, store.GroupDay:
		default:
			return o, fs, errors.New("invalid stats group")
		}
	}
	if command == "export" {
		if o.json {
			if formatSet && format != "json" {
				return o, fs, errors.New("--json conflicts with --format")
			}
			format = "json"
		}
		o.format = export.Format(format)
		if o.format != export.JSON && o.format != export.Markdown {
			return o, fs, errors.New("format must be markdown or json")
		}
	}
	if command == "read" {
		if replies != "final" && replies != "all" {
			return o, fs, errors.New("replies must be final or all")
		}
		if o.full && !turnSet {
			return o, fs, errors.New("--full requires --turn")
		}
		if o.readOptions.ItemBytes <= 0 || o.readOptions.SessionBytes <= 0 {
			return o, fs, errors.New("byte limits must be positive")
		}
		o.readOptions.Turn = o.turn
		if beforeSet {
			o.readOptions.Before = &o.before
		}
		o.readOptions.Full = o.full
		o.readOptions.JSON = o.json
		o.readOptions.AllReplies = replies == "all"
	}

	return o, fs, nil
}

func orderFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positional = append(positional, arg)
			continue
		}
		name, _, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if name == "help" || name == "h" {
			return []string{"-h"}, nil
		}
		f := fs.Lookup(name)
		if f == nil {
			return nil, fmt.Errorf("unknown flag %q", arg)
		}
		flags = append(flags, arg)
		boolean, ok := f.Value.(interface{ IsBoolFlag() bool })
		if !hasValue && (!ok || !boolean.IsBoolFlag()) {
			if i+1 == len(args) {
				return nil, fmt.Errorf("flag %s requires a value", arg)
			}
			i++
			flags = append(flags, args[i])
		}
	}
	return append(append(flags, "--"), positional...), nil
}
