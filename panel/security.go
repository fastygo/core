package panel

import (
	"context"
	"net/http"
	"strings"
	"time"

	fgauth "github.com/fastygo/auth"
	lgauth "go.laravel.com/auth"
)

const (
	defaultIdleTimeout = 30 * time.Minute
	defaultConfirmTTL  = 15 * time.Minute
)

// idleTimeout returns the idle timeout reported to the UI for the request's
// tenant: the explicit panel configuration when set, otherwise the tenant's
// auth configuration (0 disables the timeout).
func (p *Panel) idleTimeout(ctx context.Context) time.Duration {
	if p.cfg.IdleTimeout > 0 {
		return p.cfg.IdleTimeout
	}
	cfg, err := p.tenantAuthConfig(ctx, activeTenantID(ctx))
	if err != nil {
		return defaultIdleTimeout
	}
	if cfg.IdleTimeout.Minutes <= 0 {
		return 0
	}
	return time.Duration(cfg.IdleTimeout.Minutes) * time.Minute
}

// RequireConfirmation enforces a recent password confirmation for a sensitive action.
// Modules use it from their HandleAPI routes. It writes the error response and returns false
// when the action must not proceed.
func (p *Panel) RequireConfirmation(w http.ResponseWriter, r *http.Request, _ Session) bool {
	return p.authHandlers.RequireConfirmation(w, r)
}

// IsConfirmed reports whether the session has recently re-confirmed its password.
func (p *Panel) IsConfirmed(ctx context.Context, _ Session) bool {
	if fgauth.Session(ctx) == nil || lgauth.User[fgauth.User](ctx) == nil {
		return false
	}
	ttl := p.cfg.ConfirmTTL
	if ttl <= 0 {
		cfg, err := p.tenantAuthConfig(ctx, activeTenantID(ctx))
		if err != nil {
			return false
		}
		ttl = fgauth.DefaultPasswordConfirmationLifetime
		if cfg.PasswordConfirmation.WithinMinutes > 0 {
			ttl = time.Duration(cfg.PasswordConfirmation.WithinMinutes) * time.Minute
		}
	}
	ok, err := fgauth.PasswordConfirmed(ctx, ttl, time.Now())
	return err == nil && ok
}

// sensitiveRoute reports whether a registered route always requires password confirmation.
func (p *Panel) sensitiveRoute(w http.ResponseWriter, r *http.Request, s Session, pattern string) bool {
	_, path, _ := strings.Cut(pattern, " ")
	method := r.Method
	if method == http.MethodGet || method == http.MethodHead {
		return true
	}
	path = strings.TrimPrefix(path, p.cfg.Path)
	switch path {
	case "/api/plugins/mcp/keys":
		if method == http.MethodPost {
			if !p.pluginGuard(w, r, s, "mcp") {
				return false
			}
			return p.RequireConfirmation(w, r, s)
		}
	case "/api/plugins/mcp/keys/{id}":
		if method == http.MethodDelete {
			if !p.pluginGuard(w, r, s, "mcp") {
				return false
			}
			return p.RequireConfirmation(w, r, s)
		}
	case "/api/plugins/backups/{name}/restore":
		if !p.pluginGuard(w, r, s, "backups") {
			return false
		}
		return p.RequireConfirmation(w, r, s)
	case "/api/roles/{name}":
		if !p.requireOps(w, s) {
			return false
		}
		return p.RequireConfirmation(w, r, s)
	case "/api/users/{username}":
		if !p.requireAdmin(w, s) {
			return false
		}
		return p.RequireConfirmation(w, r, s)
	case "/api/settings":
		if !IsOrgAdmin(s.Role) {
			writeErr(w, http.StatusForbidden, "forbidden", "Only administrators can manage application settings.")
			return false
		}
		return p.RequireConfirmation(w, r, s)
	case "/api/auth-constructor":
		if method == http.MethodPut {
			if !p.requireAuthConstructorAdmin(w, s) {
				return false
			}
			return p.RequireConfirmation(w, r, s)
		}
	case "/api/pii/unflag":
		return p.requirePIIAdmin(w, r, s)
	case "/api/profile/two-factor/disable", "/api/profile/two-factor/recovery-codes":
		return p.RequireConfirmation(w, r, s)
	}
	return true
}
