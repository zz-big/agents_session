package main

import (
	"context"
	"os"

	"asx/internal/app"
	"asx/internal/config"
)

var program = config.Name()

func main() {
	deps := defaults()
	deps.cwd, deps.cwdErr = os.Getwd()
	deps.interrupt = app.UntilStopped
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, deps))
}
