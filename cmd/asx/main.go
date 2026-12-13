package main

import (
	"context"
	"os"
	"os/signal"
)

func main() {
	deps := defaults()
	deps.cwd, deps.cwdErr = os.Getwd()
	deps.interrupt = func(ctx context.Context) (context.Context, context.CancelFunc) {
		return signal.NotifyContext(ctx, os.Interrupt)
	}
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, deps))
}
