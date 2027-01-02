package panel_test

import (
	"github.com/fastygo/core/panel"
	"go.laravel.com/web"
	"net/http"
	"net/http/httptest"
	"time"
)

// deadlineRecorder lets in-memory unit tests exercise handlers that require
// read deadlines. Real-connection tests pass through unchanged.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
}

func (deadlineRecorder) SetReadDeadline(time.Time) error { return nil }

func withTestDeadlines(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rec, ok := w.(*httptest.ResponseRecorder); ok {
			h.ServeHTTP(deadlineRecorder{rec}, r)
			return
		}
		h.ServeHTTP(w, r)
	})
}

var mountedTestRoutes = map[*panel.Panel]func() []web.Route{}
