package appkit

import (
	"bytes"
	"context"
	"errors"
	"net/http"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/store/sqlstore"
)

type pausedKey struct{}

type pausedFlag struct{ paused bool }

type trackingGate struct {
	inner *sqlstore.PauseGate
}

func (g trackingGate) Enter(ctx context.Context) (func(), error) {
	release, err := g.inner.Enter(ctx)
	if err != nil && errors.Is(err, domain.ErrWritePaused) {
		if flag, ok := ctx.Value(pausedKey{}).(*pausedFlag); ok {
			flag.paused = true
		}
	}
	return release, err
}

type captureWriter struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
	hold   bool
}

func (w *captureWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	if status >= 500 {
		w.hold = true
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *captureWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *captureWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.hold || w.status >= 500 {
		w.hold = true
		return w.buf.Write(p)
	}
	return w.ResponseWriter.Write(p)
}

func mapPausedWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flag := &pausedFlag{}
		r = r.WithContext(context.WithValue(r.Context(), pausedKey{}, flag))
		cw := &captureWriter{ResponseWriter: w}
		next.ServeHTTP(cw, r)
		if flag.paused && (cw.hold || cw.status >= 500) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("{\"error\":{\"code\":\"write_paused\",\"message\":\"Writes are temporarily paused.\"}}"))
			return
		}
		if cw.hold {
			status := cw.status
			if status == 0 {
				status = http.StatusInternalServerError
			}
			w.WriteHeader(status)
			_, _ = w.Write(cw.buf.Bytes())
			return
		}
		if cw.status == 0 {
			return
		}
	})
}
