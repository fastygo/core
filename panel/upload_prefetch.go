package panel

import (
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/middleware"
	"go.laravel.com/web"
)

// WithStreamingUploads replaces Laravel Go's global method-spoofing middleware
// so that it does not prefetch multipart uploads and CSV imports before the
// panel applies its read deadlines. Other requests keep the original behavior.
func WithStreamingUploads(global web.Stack) web.Stack {
	out := slices.Clone(global)
	for i, m := range out {
		if spoof, ok := m.(middleware.SpoofMethods); ok {
			out[i] = streamingUploadMethods{original: spoof}
		}
	}
	return out
}

type streamingUploadMethods struct {
	original middleware.SpoofMethods
}

func (m streamingUploadMethods) Handle(r *web.Request, next web.Next) *web.Response {
	if r.Method != http.MethodPost || r.Header.Get("X-HTTP-Method-Override") != "" || !isPanelUpload(r.URL.Path) {
		return m.original.Handle(r, next)
	}
	switch method := strings.ToUpper(r.URL.Query().Get("_method")); method {
	case http.MethodPut, http.MethodPatch, http.MethodDelete:
		r.Method = method
	}
	return next(r)
}

func isPanelUpload(path string) bool {
	path = strings.TrimSuffix(path, "/")
	if strings.HasSuffix(path, "/api/uploads") {
		return true
	}
	i := strings.LastIndex(path, "/api/resources/")
	if i < 0 {
		return false
	}
	parts := strings.Split(path[i+len("/api/resources/"):], "/")
	return len(parts) == 3 && parts[0] != "" && parts[1] != "" && parts[2] == "import.csv"
}
