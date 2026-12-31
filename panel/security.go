package panel

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/core/meta"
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

func (p *Panel) confirmation(ctx context.Context, s Session) (time.Time, bool, error) {
	if s.TokenHash == "" {
		return time.Time{}, false, nil
	}
	st, err := p.meta.SecurityState(ctx, s.TokenHash)
	if err != nil {
		return time.Time{}, false, err
	}
	ok := !st.ConfirmedUntil.IsZero() && time.Now().Before(st.ConfirmedUntil) && st.ConfirmedOwner == meta.SecurityOwner(s)
	return st.ConfirmedUntil, ok, nil
}

// IsConfirmed reports whether the session has recently re-confirmed its password.
// It fails closed when the panel store cannot be read.
func (p *Panel) IsConfirmed(s Session) bool {
	_, ok, err := p.confirmation(context.Background(), s)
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
	case "/api/pii/unflag":
		return p.requirePIIAdmin(w, r, s)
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
	allowed, wait, err := p.meta.ReserveConfirmationAttempt(r.Context(), username, time.Now(), confirmationAttemptLimit, confirmationAttemptWindow)
	if err != nil {
		p.log.Error("password confirmation rate limit", "error", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return
	}
	if !allowed {
		seconds := int((wait + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeErr(w, http.StatusTooManyRequests, "confirmation_rate_limited", "Too many password confirmation attempts. Try again later.")
		return
	}
	id, _, err := p.cfg.Auth.Authenticate(r.Context(), username, body.Password)
	if err != nil || (id.Username != "" && id.Username != username) {
		if s.TokenHash != "" {
			_ = p.meta.SetConfirmation(r.Context(), s.TokenHash, "", time.Time{})
		}
		_ = p.meta.WriteLog(context.WithoutCancel(r.Context()), activeTenantID(r.Context()), "warning", "password confirmation failed", map[string]any{"username": username})
		writeErr(w, http.StatusUnauthorized, "invalid_credentials", "Invalid password.")
		return
	}
	if err := p.meta.ClearConfirmationAttempts(r.Context(), username); err != nil {
		p.log.Error("clear password confirmation attempts", "error", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return
	}
	exp := time.Now().Add(p.confirmTTL())
	if err := p.meta.SetConfirmation(r.Context(), s.TokenHash, meta.SecurityOwner(s), exp); err != nil {
		p.log.Error("store password confirmation", "error", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"confirmed": true,
		"expiresAt": exp.UTC().Format(time.RFC3339),
	})
}
