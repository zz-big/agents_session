// asx is the read-only CLI; it works while the app is not running.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"asx/internal/app"
	"asx/internal/config"
	"asx/internal/service"
)

type command struct {
	name, usage string
	run         func(ctx context.Context, s *service.Sessions, args []string) error
}

var commands = []command{
	{"search", "search <query>", notImplemented},
	{"show", "show <agent> <session-id>", notImplemented},
	{"stats", "stats [--by agent|model|repo|day]", notImplemented},
	{"export", "export <agent> <session-id> [--format markdown|json]", notImplemented},
	{"status", "status", notImplemented},
	{"doctor", "doctor", notImplemented},
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	for _, c := range commands {
		if c.name != os.Args[1] {
			continue
		}
		cfg, err := config.Default()
		if err != nil {
			fail(err)
		}
		s, closeFn, err := app.OpenReadOnly(cfg)
		if err != nil {
			fail(err)
		}
		err = c.run(context.Background(), s, os.Args[2:])
		closeFn()
		if err != nil {
			fail(err)
		}
		return
	}
	usage()
	os.Exit(2)
}

func notImplemented(context.Context, *service.Sessions, []string) error {
	return errors.ErrUnsupported // TODO: implement each command
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: asx <command>")
	for _, c := range commands {
		fmt.Fprintln(os.Stderr, "  "+c.usage)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "asx:", err)
	os.Exit(1)
}
