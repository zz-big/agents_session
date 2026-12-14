package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"asx/internal/config"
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

type common struct {
	command      string
	rawArgs      []string
	args         []string
	json         bool
	redactErrors bool
}

type runner func(ctx context.Context, w io.Writer, cfg config.Config, d dependencies) error

type parsed struct {
	common
	run runner
}

type binder[T any] func(fs *flag.FlagSet, o *T, c *common, loc *time.Location) func() error

type handler[T any] func(ctx context.Context, w io.Writer, cfg config.Config, c common, o T, d dependencies) error

func define[T any](name string, usage []usage, bind binder[T], run handler[T]) command {
	return command{name: name, usage: usage, setup: func(fs *flag.FlagSet, c *common, loc *time.Location) (func() error, runner) {
		o := new(T)
		return bind(fs, o, c, loc), func(ctx context.Context, w io.Writer, cfg config.Config, d dependencies) error {
			return run(ctx, w, cfg, *c, *o, d)
		}
	}}
}

func parseOptions(name string, args []string, loc *time.Location) (parsed, *flag.FlagSet, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	cmd, ok := lookupCommand(name)
	if !ok {
		return parsed{}, fs, fmt.Errorf("unknown command %q", name)
	}
	c := &common{command: name, rawArgs: append([]string(nil), args...)}
	fs.BoolVar(&c.json, "json", false, "print one JSON document")
	check, run := cmd.setup(fs, c, loc)
	ordered, err := orderFlags(fs, args)
	if err != nil {
		return parsed{}, fs, err
	}
	if err = fs.Parse(ordered); err != nil {
		return parsed{}, fs, err
	}
	c.args = fs.Args()
	if err := check(); err != nil {
		return parsed{}, fs, err
	}
	return parsed{common: *c, run: run}, fs, nil
}

func given(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) { found = found || f.Name == name })
	return found
}

type choice[T ~string] struct {
	p       *T
	allowed []T
}

func oneOf[T ~string](p *T, def T, allowed ...T) choice[T] {
	*p = def
	return choice[T]{p, allowed}
}

func (c choice[T]) String() string {
	if c.p == nil {
		return ""
	}
	return string(*c.p)
}

func (c choice[T]) Set(v string) error {
	if !slices.Contains(c.allowed, T(v)) {
		names := make([]string, len(c.allowed))
		for i, a := range c.allowed {
			names[i] = string(a)
		}
		return fmt.Errorf("must be one of %s", strings.Join(names, ", "))
	}
	*c.p = T(v)
	return nil
}

type count struct {
	p   *int
	min int
}

func atLeast(p *int, def, min int) count {
	*p = def
	return count{p, min}
}

func (c count) String() string {
	if c.p == nil {
		return ""
	}
	return strconv.Itoa(*c.p)
}

func (c count) Set(v string) error {
	n, err := strconv.Atoi(v)
	if err != nil {
		return errors.New("must be a whole number")
	}
	if n < c.min {
		return fmt.Errorf("must be at least %d", c.min)
	}
	*c.p = n
	return nil
}

func noArgs(c *common) error {
	if len(c.args) != 0 {
		return errors.New("unexpected positional arguments")
	}
	return nil
}

type query struct {
	machine   string
	all, here bool
	filters   filterOptions
	filter    store.SessionFilter
}

func (q *query) bind(fs *flag.FlagSet, here, all string) {
	fs.StringVar(&q.machine, "machine", "", "query this other machine instead of this one")
	if here != "" {
		fs.BoolVar(&q.here, "here", false, here)
	}
	if all != "" {
		fs.BoolVar(&q.all, "all", false, all)
	}
	q.filters.bind(fs)
}

func (q *query) parse(loc *time.Location, mainOnlyByDefault bool) error {
	if q.all && q.machine != "" {
		return errors.New("--all and --machine exclude each other")
	}
	var err error
	if q.filter, err = q.filters.query(loc); err != nil {
		return err
	}
	if mainOnlyByDefault && q.filters.subagents == "" {
		mainOnly := false
		q.filter.Subagent = &mainOnly
	}
	return nil
}

func (q query) sessionFilter(d dependencies) (store.SessionFilter, error) {
	filter := q.filter
	if !q.here {
		return filter, nil
	}
	cwd, err := workingDirectory(d)
	if err != nil {
		return store.SessionFilter{}, err
	}
	filter.CwdUnder = &cwd
	return filter, nil
}

type page struct {
	limit  int
	cursor string
}

func limitFlag(fs *flag.FlagSet, p *int, def int, usage string) {
	fs.Var(atLeast(p, def, 1), "limit", usage)
}

func (p *page) bind(fs *flag.FlagSet) {
	limitFlag(fs, &p.limit, store.DefaultPageSize, fmt.Sprintf("page size, at most %d", store.MaxPageSize))
	fs.StringVar(&p.cursor, "cursor", "", "cursor returned by the same query")
}

func checkReferences(c *common, countOK bool) error {
	if !countOK {
		return fmt.Errorf("%s requires agent/ID or latest[~N]", c.command)
	}
	for _, ref := range c.args {
		if _, err := parseRef(ref); err != nil {
			return err
		}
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
