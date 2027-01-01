package panel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	fgauth "github.com/fastygo/auth"
	lgauth "go.laravel.com/auth"
	"go.laravel.com/rate"
)

const (
	defaultIdleTimeout        = 30 * time.Minute
	defaultConfirmTTL         = 15 * time.Minute
	confirmationAttemptLimit  = 5
	confirmationAttemptWindow = 15 * time.Minute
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

func (p *Panel) confirmation(ctx context.Context, _ Session) (time.Time, bool, error) {
	err := fgauth.RequirePasswordConfirmed[fgauth.User](ctx, p.confirmTTL(), time.Now())
	if err == nil {
		return time.Now().Add(p.confirmTTL()), true, nil
	}
	if errors.Is(err, fgauth.ErrPasswordConfirmationRequired) || errors.Is(err, lgauth.ErrUnauthenticated) || errors.Is(err, fgauth.ErrNoSession) {
		return time.Time{}, false, nil
	}
	return time.Time{}, false, err
}

// IsConfirmed reports whether the session has recently re-confirmed its password.
func (p *Panel) IsConfirmed(ctx context.Context, s Session) bool {
	_, ok, err := p.confirmation(ctx, s)
	return err == nil && ok
}

// RequireConfirmation enforces a recent password confirmation for a sensitive action.
// Modules use it from their HandleAPI routes. It writes the error response and returns false
// when the action must not proceed.
func (p *Panel) RequireConfirmation(w http.ResponseWriter, r *http.Request, s Session) bool {
	_, ok, err := p.confirmation(r.Context(), s)
	if err != nil {
		p.log.Error("read password confirmation", "error", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return false
	}
	if !ok {
		writeErr(w, http.StatusForbidden, "password_confirmation_required", "Confirm your password to continue.")
		return false
	}
	return true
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

func (p *Panel) handleConfirmStatus(w http.ResponseWriter, r *http.Request, s Session) {
	exp, ok, err := p.confirmation(r.Context(), s)
	if err != nil {
		p.log.Error("read password confirmation", "error", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return
	}
	resp := map[string]any{"confirmed": ok}
	if ok {
		resp["expiresAt"] = exp.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (p *Panel) handleConfirmPassword(w http.ResponseWriter, r *http.Request, s Session) {
	wr := fgauth.WebRequest(r.Context())
	if wr == nil {
		writeErr(w, http.StatusInternalServerError, "no_session", "Session middleware is not configured.")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil || body.Password == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "Password is required.")
		return
	}
	// The person at the keyboard confirms with their own password, also while impersonating.
	username := s.Username
	if s.Impersonator != "" {
		username = s.Impersonator
	}
	rateKey := "panel:confirm:" + strings.ToLower(strings.TrimSpace(username))
	if _, err := rate.Attempt(r.Context(), rateKey, rate.Per(confirmationAttemptLimit, confirmationAttemptWindow)); err != nil {
		w.Header().Set("Retry-After", strconv.Itoa(int(confirmationAttemptWindow.Seconds())))
		writeErr(w, http.StatusTooManyRequests, "confirmation_rate_limited", "Too many password confirmation attempts. Try again later.")
		return
	}
	if err := lgauth.ConfirmPassword(wr, body.Password); err != nil {
		fgauth.ClearPasswordConfirmation(r.Context())
		_ = p.meta.WriteLog(context.WithoutCancel(r.Context()), activeTenantID(r.Context()), "warning", "password confirmation failed", map[string]any{"username": username})
		writeErr(w, http.StatusUnauthorized, "invalid_credentials", "Invalid password.")
		return
	}
	_ = rate.Clear(r.Context(), rateKey)
	exp := time.Now().Add(p.confirmTTL())
	writeJSON(w, http.StatusOK, map[string]any{
		"confirmed": true,
		"expiresAt": exp.UTC().Format(time.RFC3339),
	})
}
