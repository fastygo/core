package panel

import (
	"net/url"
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
	h := fgauth.BufferedHandler(rawH)
	mcpH := fgauth.BufferedHandler(p.MCPHandler())

	r.Any(MCPPath, mcpH).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	r.Handle("POST "+base+"/api/uploads", rawH).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	r.Handle("POST "+base+"/api/resources/{dataset}/{collection}/import.csv", rawH).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	r.Any(base+"/{path...}", h).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	r.Any(base, h).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	// The framework's default callback is /auth/{provider}/callback. Honor
	// custom callback paths from auth.config.json as well.
	if p.cfg.Social.Enabled() {
		seen := []string{}
		for _, sp := range p.cfg.Social.config.Social.Providers {
			path := "/auth/" + sp.Name + "/callback"
			if sp.RedirectURL != "" {
				u, err := url.Parse(sp.RedirectURL)
				if err != nil || u.Path == "" {
					continue
				}
				path = u.Path
			}
			if path == base+"/api/auth/social/"+sp.Name+"/callback" || slices.Contains(seen, path) ||
				!strings.HasPrefix(path, "/") || strings.ContainsAny(path, "{}") {
				continue
			}
			if path == base || path == base+"/" || path == MCPPath || path == base+"/two-factor-challenge" {
				continue
			}
			seen = append(seen, path)
			r.Get(path, fgauth.BufferedHandler(p.socialCallbackHandler(sp.Name))).Middleware(mw...)
		}
	}
	// Named routes required by Laravel Go TwoFactorAuthenticatable and SendResetLink.
	r.Get(base+"/two-factor-challenge", h).Name("two-factor.challenge").Middleware(mw...)
	r.Get(base+"/reset-password/{token}", h).Name("password.reset").Middleware(mw...)
}

// panelIdle applies the current handler set's idle middleware, so a rebuilt
// handler set (after SetTestIdleTimeout) is used.
type panelIdle struct{ p *Panel }

func (m panelIdle) Handle(r *web.Request, next web.Next) *web.Response {
	return m.p.authHandlers.IdleMiddleware().Handle(r, next)
}

var _ web.Middleware = panelIdle{}
