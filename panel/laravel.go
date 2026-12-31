package panel

import (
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
	rawH := p.Handler()
	h := fgauth.BufferedHandler(rawH)
	mcpH := fgauth.BufferedHandler(p.MCPHandler())

	r.Any(MCPPath, mcpH).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	r.Handle("POST "+base+"/api/uploads", rawH).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	r.Handle("POST "+base+"/api/resources/{dataset}/{collection}/import.csv", rawH).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	r.Any(base+"/{path...}", h).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	r.Any(base, h).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Middleware(mw...)
	// Named routes required by Laravel Go TwoFactorAuthenticatable and SendResetLink.
	r.Get(base+"/two-factor-challenge", h).Name("two-factor.challenge").Middleware(mw...)
	r.Get(base+"/reset-password/{token}", h).Name("password.reset").Middleware(mw...)
}
