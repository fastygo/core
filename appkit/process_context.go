package appkit

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// processContext is the root context for process startup. It is canceled on SIGINT or SIGTERM.
//
// context.Background is the parent because this is the process root. Options is the
// entry point used by laravel.Run, and that call has no caller context to pass in.
// Callers that already have a context should use NewOptions, which accepts it.
// When NewOptions receives a nil context, it falls back to this process root.
func processContext() context.Context {
	ctx, _ := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	return ctx
}
