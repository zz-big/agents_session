package app

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

func UntilStopped(ctx context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
}
