package panel

import (
	"encoding/json"
	"net/http"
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

// IsConfirmed reports whether the session has recently re-confirmed its password.
func (p *Panel) IsConfirmed(s Session) bool {
	if s.TokenHash == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	exp, ok := p.confirmed[s.TokenHash]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(p.confirmed, s.TokenHash)
		return false
	}
	return true
}

func (p *Panel) handleConfirmStatus(w http.ResponseWriter, _ *http.Request, s Session) {
	p.mu.Lock()
	exp, ok := p.confirmed[s.TokenHash]
	if ok && time.Now().After(exp) {
		delete(p.confirmed, s.TokenHash)
		ok = false
	}
	p.mu.Unlock()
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
	if _, _, err := p.cfg.Auth.Authenticate(r.Context(), s.Username, body.Password); err != nil {
		writeErr(w, http.StatusUnauthorized, "invalid_credentials", "Invalid password.")
		return
	}
	exp := time.Now().Add(p.confirmTTL())
	p.mu.Lock()
	if p.confirmed == nil {
		p.confirmed = map[string]time.Time{}
	}
	p.confirmed[s.TokenHash] = exp
	p.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"confirmed": true,
		"expiresAt": exp.UTC().Format(time.RFC3339),
	})
}
