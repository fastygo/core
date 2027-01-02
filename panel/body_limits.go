package panel

import (
	"context"
	"fmt"
	"github.com/fastygo/server/pkg/httpapi"
	"github.com/fastygo/server/pkg/requestbody"
	"net/http"
	"strings"
	"sync"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/server/pkg/mcp"
)

// Defaults for Config.MaxRequestBytes, Config.MaxSnapshotBytes and
// Config.MaxSnapshotImports. They match fastygo/server ADR-0033.
const (
	DefaultMaxRequestBytes    int64 = requestbody.DefaultMaxBytes
	DefaultMaxSnapshotBytes   int64 = httpapi.DefaultMaxSnapshotBytes
	DefaultMaxSnapshotImports       = 1
)

func (p *Panel) maxRequestBytes() int64 {
	if p.cfg.MaxRequestBytes > 0 {
		return p.cfg.MaxRequestBytes
	}
	return DefaultMaxRequestBytes
}

func (p *Panel) maxSnapshotBytes() int64 {
	if p.cfg.MaxSnapshotBytes > 0 {
		return p.cfg.MaxSnapshotBytes
	}
	return DefaultMaxSnapshotBytes
}

func (p *Panel) maxSnapshotImports() int {
	if p.cfg.MaxSnapshotImports > 0 {
		return p.cfg.MaxSnapshotImports
	}
	return DefaultMaxSnapshotImports
}

// initLimits validates the body limits and prepares the CSV import slots.
// A negative limit is a configuration error, as in fastygo/server ADR-0033.
func (p *Panel) initLimits() {
	switch {
	case p.cfg.MaxRequestBytes < 0:
		p.initErr = fmt.Errorf("MaxRequestBytes must not be negative")
	case p.cfg.MaxSnapshotBytes < 0:
		p.initErr = fmt.Errorf("MaxSnapshotBytes must not be negative")
	case p.cfg.MaxSnapshotImports < 0:
		p.initErr = fmt.Errorf("MaxSnapshotImports must not be negative")
	}
	if p.initErr == nil {
		if err := p.cfg.BodyDeadlines.Validate(); err != nil {
			p.initErr = fmt.Errorf("body deadlines: %w", err)
		}
	}
	p.csvImports = make(chan struct{}, p.maxSnapshotImports())
}

// InitError returns a configuration error found while creating the panel,
// such as a negative body limit. Startup must fail when it is not nil.
func (p *Panel) InitError() error {
	return p.initErr
}

// limitRequestBody attaches the server's body reader to requests that carry a
// body. Streamed handlers use requestbody directly for uploads, imports and
// JSON; module routes that read r.Body get the same reader lazily. Uploads and
// CSV imports have their own limits. Buffered auth routes cannot set read
// deadlines; their small bodies are bounded by size and by SERVER_BODY_TIMEOUT.
func (p *Panel) limitRequestBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		upload := path == p.cfg.Path+"/api/uploads"
		csv := strings.HasPrefix(path, p.cfg.Path+"/api/resources/") && strings.HasSuffix(path, "/import.csv")
		if isBufferedBody(r) {
			if r.Body != nil && r.Body != http.NoBody && r.Method != http.MethodGet && r.Method != http.MethodHead && !upload && !csv {
				r.Body = http.MaxBytesReader(w, r.Body, p.maxRequestBytes())
			}
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			original := r.Body
			if original == nil {
				original = http.NoBody
			}
			b := &streamedBody{p: p, w: w, original: original}
			r = r.WithContext(context.WithValue(r.Context(), bodyStateKey{}, b))
			b.req = r
			r.Body = b
			if sr, ok := w.(*statusRecorder); ok {
				sr.body = b
			}
			defer b.Close()
		}
		next.ServeHTTP(w, r)
	})
}

// acquireCSVImport takes one CSV import slot without waiting. The returned
// release function frees the slot. ok is false when every slot is busy.
func (p *Panel) acquireCSVImport() (release func(), ok bool) {
	select {
	case p.csvImports <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-p.csvImports }) }, true
	default:
		return nil, false
	}
}

func (p *Panel) mcpPrincipal(r *http.Request) domain.Principal {
	s, ok := r.Context().Value(mcpSessionKey{}).(meta.Session)
	if !ok {
		return nil
	}
	return p.Principal(r.Context(), s)
}

// mcpInitError builds the MCP handler once and returns its construction error.
func (p *Panel) mcpInitError() error {
	p.mcpOnce.Do(func() {
		h, err := mcp.NewHandler(p.svc, p.mcpPrincipal, mcp.WithConfig(mcp.Config{
			MaxRequestBytes:        p.maxRequestBytes(),
			RequestBodyIdleTimeout: p.cfg.BodyDeadlines.RequestBodyIdleTimeout,
			RequestBodyWindow:      p.cfg.BodyDeadlines.RequestBodyWindow,
			RequestBodyMinBytes:    p.cfg.BodyDeadlines.RequestBodyMinBytes,
		}))
		if err != nil {
			p.mcpErr = fmt.Errorf("mcp handler: %w", err)
			return
		}
		p.mcpServer = h
	})
	return p.mcpErr
}
