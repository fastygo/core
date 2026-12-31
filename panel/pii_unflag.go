package panel

import (
	"context"
	"net/http"
	"sync"
)

// PIIUnflag connects an application's approved PII removals to the panel.
// Removals are applied only by an administrator with a recent password confirmation.
type PIIUnflag struct {
	Pending func(ctx context.Context) ([]string, error)
	Apply   func(ctx context.Context, s Session) error
	mu      *sync.Mutex
}

// SetPIIUnflag registers the application's PII removal handler.
func (p *Panel) SetPIIUnflag(h PIIUnflag) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.piiUnflag = &PIIUnflag{Pending: h.Pending, Apply: h.Apply, mu: &sync.Mutex{}}
}

func (p *Panel) piiHandler() *PIIUnflag {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.piiUnflag
}

func (p *Panel) requirePIIAdmin(w http.ResponseWriter, r *http.Request, s Session) bool {
	if s.Role != "admin" || s.Impersonator != "" {
		writeErr(w, http.StatusForbidden, "forbidden", "Only administrators may remove PII flags.")
		return false
	}
	if r.Method == http.MethodPost {
		return p.RequireConfirmation(w, r, s)
	}
	return true
}

func (p *Panel) handlePIIUnflagGet(w http.ResponseWriter, r *http.Request, s Session) {
	if !p.requirePIIAdmin(w, r, s) {
		return
	}
	h := p.piiHandler()
	pending := []string{}
	if h != nil && h.Pending != nil {
		var err error
		pending, err = h.Pending(r.Context())
		if err != nil {
			p.log.Error("list pending PII removals", "error", err)
			writeErr(w, http.StatusInternalServerError, "internal", "Something went wrong.")
			return
		}
	}
	if pending == nil {
		pending = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"pending": pending})
}

func (p *Panel) handlePIIUnflagPost(w http.ResponseWriter, r *http.Request, s Session) {
	if !p.requirePIIAdmin(w, r, s) {
		return
	}
	h := p.piiHandler()
	if h == nil || h.Apply == nil {
		writeErr(w, http.StatusNotFound, "not_found", "No PII removal is available.")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.Apply(r.Context(), s); err != nil {
		p.log.Error("remove PII flags", "error", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
