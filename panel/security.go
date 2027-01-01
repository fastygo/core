package panel

import (
	"context"
	"net/http"
	"strings"
	"time"
)

const (
	defaultIdleTimeout = 30 * time.Minute
	defaultConfirmTTL  = 15 * time.Minute
)

func (p *Panel) idleTimeout() time.Duration {
	if p.cfg.IdleTimeout > 0 {
		return p.cfg.IdleTimeout
	}
	return defaultIdleTimeout
}

func (p *Panel) confirmTTL() time.Duration {
	if p.cfg.ConfirmTTL > 0 {
		return p.cfg.ConfirmTTL
	}
	return defaultConfirmTTL
}

// RequireConfirmation enforces a recent password confirmation for a sensitive action.
// Modules use it from their HandleAPI routes. It writes the error response and returns false
// when the action must not proceed.
func (p *Panel) RequireConfirmation(w http.ResponseWriter, r *http.Request, _ Session) bool {
	return p.authHandlers.RequireConfirmation(w, r)
}

// IsConfirmed reports whether the session has recently re-confirmed its password.
func (p *Panel) IsConfirmed(ctx context.Context, _ Session) bool {
	return p.authHandlers.IsConfirmed(ctx)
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
	case "/api/roles/{name}", "/api/users/{username}":
		if !p.requireAdmin(w, s) {
			return false
		}
		return p.RequireConfirmation(w, r, s)
	case "/api/settings":
		if !p.Can(r.Context(), s.Role, "*", "roles") {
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
