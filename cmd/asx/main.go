// asx is a short-lived read-only CLI over the local derived database.
package main

import (
	"context"
	"os"
)

func main() { os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, defaults())) }
