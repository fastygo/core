package panel

import (
	"context"
	"log/slog"

	"github.com/fastygo/core/meta"
)

// logTee copies warnings and errors written through the panel logger to the log viewer.
type logTee struct {
	slog.Handler
	meta *meta.Store
}

func (h logTee) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn && h.meta != nil {
		attrs := map[string]any{}
		r.Attrs(func(a slog.Attr) bool {
			attrs[a.Key] = a.Value.Any()
			return true
		})
		level := "warn"
		if r.Level >= slog.LevelError {
			level = "error"
		}
		_ = h.meta.WriteLog(context.WithoutCancel(ctx), activeTenantID(ctx), level, r.Message, attrs)
	}
	return h.Handler.Handle(ctx, r)
}

func (h logTee) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logTee{Handler: h.Handler.WithAttrs(attrs), meta: h.meta}
}

func (h logTee) WithGroup(name string) slog.Handler {
	return logTee{Handler: h.Handler.WithGroup(name), meta: h.meta}
}
