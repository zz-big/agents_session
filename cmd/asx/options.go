package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"asx/internal/export"
	"asx/internal/model"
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
	cursor      string
	filter      store.SessionFilter
	fields      []store.SearchField
	sort        store.SearchSort
	group       store.StatsGroup
	format      export.Format
}

func (o options) key() model.SessionKey {
	return model.SessionKey{Agent: model.Agent(o.args[0]), NativeID: o.args[1]}
}

// parseOptions is the only flag/filter parser. Store query objects are built
// here so command handlers neither reinterpret dates nor invent defaults.
func parseOptions(command string, args []string, loc *time.Location) (options, *flag.FlagSet, error) {
	o := options{command: command, rawArgs: append([]string(nil), args...), turn: -1}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	switch command {
	case "list", "search", "show", "stats", "export", "status", "doctor":
	default:
		return o, fs, fmt.Errorf("unknown command %q", command)
	}
	fs.BoolVar(&o.json, "json", false, "print one JSON document")
	var filters filterOptions
	var fields, sort, group, format string
	if command == "list" || command == "search" || command == "stats" {
		filters.bind(fs)
	}
	if command == "list" || command == "search" || command == "show" || command == "doctor" {
		limit := store.DefaultPageSize
		if command == "doctor" {
			limit = 20
		}
		fs.IntVar(&o.limit, "limit", limit, "page size; for doctor, how many source errors and diagnostics to list")
	}
	if command == "list" || command == "search" {
		fs.StringVar(&o.cursor, "cursor", "", "cursor returned by the same query")
	}
	if command == "search" {
		fs.StringVar(&fields, "fields", "", "comma-separated search fields")
		fs.StringVar(&sort, "sort", "time", "time or relevance")
	}
	if command == "show" {
		fs.BoolVar(&o.full, "full", false, "show stored reasoning and tool result bodies")
		fs.IntVar(&o.turn, "turn", -1, "one turn sequence")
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
	case "list", "stats", "status", "doctor":
		if len(o.args) != 0 {
			return o, fs, errors.New("unexpected positional arguments")
		}
	case "search":
		if len(o.args) == 0 {
			return o, fs, errors.New("search requires text")
		}
	case "show", "export":
		if len(o.args) != 2 || o.args[0] == "" || o.args[1] == "" {
			return o, fs, errors.New("expected <agent> <session-id>")
		}
	}
	turnSet, formatSet := false, false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "turn" {
			turnSet = true
		}
		if f.Name == "format" {
			formatSet = true
		}
	})
	if turnSet && o.turn < 0 {
		return o, fs, errors.New("turn must be non-negative")
	}
	o.limit = store.PageSize(o.limit)
	o.filter, err = filters.query(loc)
	if err != nil {
		return o, fs, err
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
	return o, fs, nil
}

// Standard flag parsing stops at a positional argument. Keep one flag parser
// while allowing documented commands such as show <agent> <id> --full.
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
