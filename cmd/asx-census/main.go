package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"

	"asx/internal/app"
	"asx/internal/config"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "asx-census:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	cfg, err := config.Default()
	if err != nil {
		return err
	}
	census, err := app.Census(ctx, cfg)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(census)
}
