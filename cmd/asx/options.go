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
	run         runFunc
	args        []string
	rawArgs     []string
	json        bool
	limit       int
	cursor      string
	filter      store.SessionFilter
	fields      []store.SearchField
	sort        store.SearchSort
	group       store.StatsGroup
	format      export.Format
	here, watch bool
	machine     string
	all         bool
	raw         bool
	readOptions readview.Options
}

type flagValues struct {
	fs                                   *flag.FlagSet
	loc                                  *time.Location
	filters                              filterOptions
	fields, sort, group, format, replies string
	before                               int
}

func (v *flagValues) set(name string) bool {
	found := false
	v.fs.Visit(func(f *flag.Flag) { found = found || f.Name == name })
	return found
}

func parseOptions(name string, args []string, loc *time.Location) (options, *flag.FlagSet, error) {
	o := options{command: name, rawArgs: append([]string(nil), args...)}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	cmd, ok := lookupCommand(name)
	if !ok {
		return o, fs, fmt.Errorf("unknown command %q", name)
	}
	o.run = cmd.run
	v := flagValues{fs: fs, loc: loc}
	fs.BoolVar(&o.json, "json", false, "print one JSON document")
	cmd.flags(fs, &o, &v)
	ordered, err := orderFlags(fs, args)
	if err != nil {
		return o, fs, err
	}
	if err = fs.Parse(ordered); err != nil {
		return o, fs, err
	}
	o.args = fs.Args()
	if o.all && o.machine != "" {
		return o, fs, errors.New("--all and --machine exclude each other")
	}
	if v.set("limit") && o.limit < 1 {
		return o, fs, errors.New("limit must be positive")
	}
	o.limit = store.PageSize(o.limit)
	return o, fs, cmd.check(&o, &v)
}

var pageUsage = fmt.Sprintf("page size, at most %d", store.MaxPageSize)

func bindFilters(fs *flag.FlagSet, o *options, v *flagValues) {
	bindQueryTarget(fs, o)
	v.filters.bind(fs)
}

func bindQueryTarget(fs *flag.FlagSet, o *options) {
	fs.StringVar(&o.machine, "machine", "", "query this other machine instead of this one")
}

func bindAll(fs *flag.FlagSet, o *options, what string) {
	fs.BoolVar(&o.all, "all", false, what)
}

func bindHere(fs *flag.FlagSet, o *options, what string) {
	fs.BoolVar(&o.here, "here", false, what)
}

func bindList(fs *flag.FlagSet, o *options, v *flagValues) {
	bindHere(fs, o, "only sessions under the current working directory")
	bindAll(fs, o, "list this machine and every machine from asx remote, newest first")
	bindPage(fs, o, v)
}

func bindPage(fs *flag.FlagSet, o *options, v *flagValues) {
	bindFilters(fs, o, v)
	fs.IntVar(&o.limit, "limit", store.DefaultPageSize, pageUsage)
	fs.StringVar(&o.cursor, "cursor", "", "cursor returned by the same query")
}

func bindStatus(fs *flag.FlagSet, o *options, _ *flagValues) {
	fs.IntVar(&o.limit, "limit", 20, "how many source errors and diagnostics to list")
}

func bindCapture(fs *flag.FlagSet, o *options, _ *flagValues) {
	fs.BoolVar(&o.watch, "watch", false, "keep capturing after the first pass until interrupted")
}

func bindNothing(*flag.FlagSet, *options, *flagValues) {}

func bindRead(fs *flag.FlagSet, o *options, v *flagValues) {
	bindHere(fs, o, "latest means the latest session under the current working directory")
	bindAll(fs, o, "latest counts across this machine and every machine from asx remote")
	bindFilters(fs, o, v)
	fs.BoolVar(&o.readOptions.Raw, "raw", false, "disable redaction")
	fs.BoolVar(&o.readOptions.Tools, "tools", false, "include tool calls, never tool result bodies")
	fs.StringVar(&v.replies, "replies", "final", "final or all")
	fs.IntVar(&o.readOptions.ItemBytes, "item-bytes", readview.DefaultItemBytes, "body byte limit per item")
	fs.IntVar(&o.readOptions.SessionBytes, "session-bytes", readview.DefaultSessionBytes, fmt.Sprintf("body bytes plus %d per turn", readview.TurnCost))
	fs.BoolVar(&o.readOptions.Full, "full", false, "show stored reasoning and tool result bodies")
	fs.IntVar(&o.readOptions.Turn, "turn", -1, "one turn sequence")
	fs.IntVar(&v.before, "before", -1, "only turns before this sequence; the window ends there")
}

func bindSearch(fs *flag.FlagSet, o *options, v *flagValues) {
	bindHere(fs, o, "only sessions under the current working directory")
	bindAll(fs, o, "search this machine and every machine from asx remote, newest first")
	bindPage(fs, o, v)
	fs.BoolVar(&o.raw, "raw", false, "disable snippet redaction")
	fs.StringVar(&v.fields, "fields", "", "comma-separated search fields")
	fs.StringVar(&v.sort, "sort", "time", "time or relevance")
}

func bindStats(fs *flag.FlagSet, o *options, v *flagValues) {
	bindHere(fs, o, "only sessions under the current working directory")
	bindFilters(fs, o, v)
	fs.StringVar(&v.group, "by", "agent", "agent, model, repo or day")
}

func bindExport(fs *flag.FlagSet, o *options, v *flagValues) {
	bindHere(fs, o, "latest means the latest session under the current working directory")
	bindAll(fs, o, "latest counts across this machine and every machine from asx remote")
	bindFilters(fs, o, v)
	fs.StringVar(&v.format, "format", "markdown", "markdown or json")
}

func applyFilters(o *options, v *flagValues, mainOnlyByDefault bool) error {
	var err error
	if o.filter, err = v.filters.query(v.loc); err != nil {
		return err
	}
	if mainOnlyByDefault && v.filters.subagents == "" {
		mainOnly := false
		o.filter.Subagent = &mainOnly
	}
	return nil
}

func checkNoArgs(o *options, _ *flagValues) error {
	if len(o.args) != 0 {
		return errors.New("unexpected positional arguments")
	}
	return nil
}

func checkReferences(o *options, countOK bool) error {
	if !countOK {
		return fmt.Errorf("%s requires agent/ID or latest[~N]", o.command)
	}
	for _, ref := range o.args {
		if err := checkReference(ref); err != nil {
			return err
		}
	}
	return nil
}

func checkRemote(o *options, _ *flagValues) error {
	var sub string
	if len(o.args) > 0 {
		sub = o.args[0]
	}
	valid := len(o.args) == 0 ||
		len(o.args) == 1 && (sub == "serve" || sub == "devices") ||
		len(o.args) == 2 && (sub == "add" || sub == "remove" || sub == "allow" || sub == "block" || sub == "serve" && o.args[1] == "off")
	if !valid {
		return errors.New("usage: asx remote [add <host> | remove <host> | serve [off] | devices | allow <id> | block <id>]")
	}
	if o.json && (sub == "serve" || sub == "allow" || sub == "block" || sub == "remove") {
		return fmt.Errorf("remote %s has no --json", sub)
	}
	return nil
}

func checkProjects(o *options, _ *flagValues) error {
	if len(o.args) > 0 && (o.args[0] != "add" && o.args[0] != "remove" || len(o.args) == 1) {
		return errors.New("expected projects, projects add <dir>... or projects remove <dir>...")
	}
	return nil
}

func checkList(o *options, v *flagValues) error {
	if err := checkNoArgs(o, v); err != nil {
		return err
	}
	return applyFilters(o, v, true)
}

func checkSearch(o *options, v *flagValues) error {
	if len(o.args) == 0 {
		return errors.New("search requires text")
	}
	if err := applyFilters(o, v, false); err != nil {
		return err
	}
	o.sort = store.SearchSort(v.sort)
	if o.sort != store.SortTime && o.sort != store.SortRelevance {
		return errors.New("sort must be time or relevance")
	}
	if v.fields == "" {
		return nil
	}
	for _, s := range strings.Split(v.fields, ",") {
		f := store.SearchField(strings.TrimSpace(s))
		if len(store.KindsOf(f)) == 0 && f != store.FieldTitle {
			return fmt.Errorf("unknown search field %q", s)
		}
		o.fields = append(o.fields, f)
	}
	return nil
}

func checkRead(o *options, v *flagValues) error {
	if err := checkReferences(o, len(o.args) > 0); err != nil {
		return err
	}
	turnSet, beforeSet := v.set("turn"), v.set("before")
	if turnSet && o.readOptions.Turn < 0 {
		return errors.New("turn must be non-negative")
	}
	if beforeSet && v.before < 0 {
		return errors.New("before must be non-negative")
	}
	if turnSet && beforeSet {
		return errors.New("--turn and --before cannot be combined")
	}
	if err := applyFilters(o, v, true); err != nil {
		return err
	}
	if v.replies != "final" && v.replies != "all" {
		return errors.New("replies must be final or all")
	}
	if o.readOptions.Full && !turnSet {
		return errors.New("--full requires --turn")
	}
	if o.readOptions.ItemBytes <= 0 || o.readOptions.SessionBytes <= 0 {
		return errors.New("byte limits must be positive")
	}
	if beforeSet {
		before := v.before
		o.readOptions.Before = &before
	}
	o.readOptions.JSON = o.json
	o.readOptions.AllReplies = v.replies == "all"
	return nil
}

func checkStats(o *options, v *flagValues) error {
	if err := checkNoArgs(o, v); err != nil {
		return err
	}
	if err := applyFilters(o, v, false); err != nil {
		return err
	}
	o.group = store.StatsGroup(v.group)
	switch o.group {
	case store.GroupAgent, store.GroupModel, store.GroupRepo, store.GroupDay:
		return nil
	}
	return errors.New("invalid stats group")
}

func checkExport(o *options, v *flagValues) error {
	if err := checkReferences(o, len(o.args) == 1); err != nil {
		return err
	}
	if err := applyFilters(o, v, true); err != nil {
		return err
	}
	format := v.format
	if o.json {
		if v.set("format") && format != "json" {
			return errors.New("--json conflicts with --format")
		}
		format = "json"
	}
	o.format = export.Format(format)
	if o.format != export.JSON && o.format != export.Markdown {
		return errors.New("format must be markdown or json")
	}
	return nil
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
