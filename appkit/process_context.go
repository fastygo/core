package appkit

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// processContext is the root context for process startup. It is canceled on SIGINT or SIGTERM.
func processContext() context.Context {
	ctx, _ := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	return ctx
}
