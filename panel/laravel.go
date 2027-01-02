package panel

import (
	"context"
	"net/http"
	"slices"
	"strings"

	fgauth "github.com/fastygo/auth"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Mount attaches the panel, its MCP endpoint, and the Laravel Go named auth
// routes (two-factor.challenge, password.reset) onto a Laravel Go router.
// Panel routes disable Laravel Go's default 2 MiB body cap so the panel's own
// MaxUploadBytes (25 MB default) and chunked uploads work.
// Multipart upload and CSV import routes use r.Handle (raw body) so Laravel Go
// does not pre-parse the multipart stream before the panel's own upload handler.
func Mount(r *routing.Router, p *Panel, mw ...web.Middleware) {
	base := p.Path()
	// Enforce the idle timeout of each request's tenant configuration before
	// the panel runs. An idle session is logged out, which also clears its
	// remember-me cookie.
	mw = append(slices.Clip(mw), panelIdle{p})
	rawH := p.Handler()
	buffered := fgauth.BufferedHandler(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		rawH.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), bufferedBodyKey{}, true)))
	}))
	if err := p.InitError(); err != nil {
		panic(err)
	}
	// Raw handlers leave the body for pkg/requestbody, so its read deadlines
	// apply while the client is still sending.
	r.Handle(MCPPath, p.MCPHandler()).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	r.Handle("POST "+base+"/api/uploads", rawH).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	// Auth and other small routes that finalize the session or remember cookie
	// stay buffered so the handler runs before Laravel Go saves the session.
	// Large panel bodies and server REST routes use the streaming catch-all.
	for _, pattern := range []string{
		base + "/api/auth/{path...}",
		base + "/api/auth",
		base + "/api/profile",
		base + "/api/profile/{path...}",
		base + "/api/tenant",
		base + "/api/plugins/impersonate",
		base + "/api/plugins/impersonate/{path...}",
	} {
		r.Any(pattern, buffered).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	}
	r.Handle("POST "+base+"/api/resources/{dataset}/{collection}/import.csv", rawH).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	r.Handle(base+"/{path...}", rawH).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	r.Handle(base, rawH).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	// The framework's default callback is /auth/{provider}/callback. Mount it
	// for every provider, including providers that tenants add after startup.
	// The panel also serves {base}/api/auth/social/{provider}/callback.
	r.Get("/auth/{provider}/callback", fgauth.BufferedHandler(p.defaultSocialCallback())).Middleware(mw...)
	// Custom callback paths are mounted for the configurations known at startup.
	if social := p.startupSocial; social != nil && social.union != nil {
		for _, cb := range social.union.callbacks {
			path := cb.path
			if path == base+"/api/auth/social/"+cb.provider+"/callback" ||
				!strings.HasPrefix(path, "/") || strings.ContainsAny(path, "{}") {
				continue
			}
			if path == base || path == base+"/" || path == MCPPath || path == base+"/two-factor-challenge" {
				continue
			}
			// A tenant cannot replace an existing panel API route with its own
			// callback. Static server configuration keeps its custom paths.
			if cb.tenant && (path == base+"/api" || strings.HasPrefix(path, base+"/api/") || path == "/") {
				p.log.Warn("tenant social callback path is reserved; use a default callback route", "path", path, "provider", cb.provider)
				continue
			}
			r.Get(path, fgauth.BufferedHandler(p.socialCallbackHandler(cb.provider))).Middleware(mw...)
		}
	}
	// Named routes required by Laravel Go TwoFactorAuthenticatable and SendResetLink.
	r.Get(base+"/two-factor-challenge", buffered).Name("two-factor.challenge").Middleware(mw...)
	r.Get(base+"/reset-password/{token}", buffered).Name("password.reset").Middleware(mw...)
}

// panelIdle applies the current handler set's idle middleware, so a rebuilt
// handler set (after SetTestIdleTimeout) is used.
type panelIdle struct{ p *Panel }

func (m panelIdle) Handle(r *web.Request, next web.Next) *web.Response {
	return m.p.authHandlers.IdleMiddleware().Handle(r, next)
}

var _ web.Middleware = panelIdle{}
