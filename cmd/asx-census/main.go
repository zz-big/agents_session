package main

import (
	"context"
	"encoding/json"
	"flag"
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
	check := flag.Bool("check", false, "print only what is not verified and fail if there is any")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	cfg, err := config.Default()
	if err != nil {
		return err
	}
	census, problems, err := app.Census(ctx, cfg)
	if err != nil {
		return err
	}
	if *check {
		for _, problem := range problems {
			fmt.Println(problem)
		}
		if len(problems) > 0 {
			return fmt.Errorf("%d problems", len(problems))
		}
		fmt.Printf("%d agents verified\n", len(census))
		return nil
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(census)
}
