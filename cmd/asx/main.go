package main

import (
	"context"
	"os"
)

func main() {
	deps := defaults()
	deps.cwd, deps.cwdErr = os.Getwd()
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, deps))
}
