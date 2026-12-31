package panel

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	fgauth "github.com/fastygo/auth"
	"github.com/fastygo/core/meta"
)

type mcpScopesKey struct{}

var validMCPScopes = map[string]bool{
	fgauth.ScopeRecordsRead:  true,
	fgauth.ScopeRecordsWrite: true,
	fgauth.ScopeModulesCall:  true,
	fgauth.ScopePIIRead:      true,
}

func isValidMCPScope(sc string) bool {
	if validMCPScopes[sc] {
		return true
	}
	if ds, ok := strings.CutPrefix(sc, fgauth.ScopeDatasetPrefix); ok && strings.TrimSpace(ds) != "" {
		return true
	}
	return false
}

// mcpKeyView is the JSON representation of an API token returned by the panel.
type mcpKeyView struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	UserID     string   `json:"userId"`
	Owner      string   `json:"owner"`
	Role       string   `json:"role"`
	Prefix     string   `json:"prefix,omitempty"`
	Ending     string   `json:"ending,omitempty"`
	Scopes     []string `json:"scopes"`
	ExpiresAt  string   `json:"expiresAt,omitempty"`
	LastUsedAt string   `json:"lastUsedAt,omitempty"`
	RevokedAt  string   `json:"revokedAt,omitempty"`
	CreatedAt  string   `json:"createdAt"`
}

func tokenRecordToView(rec fgauth.TokenRecord, prefix, ending string) mcpKeyView {
	return mcpKeyView{
		ID:         rec.ID,
		Name:       rec.Name,
		UserID:     rec.UserID,
		Owner:      rec.UserID,
		Scopes:     rec.Scopes,
		Prefix:     prefix,
		Ending:     ending,
		ExpiresAt:  rec.ExpiresAt,
		LastUsedAt: rec.LastUsedAt,
		RevokedAt:  rec.RevokedAt,
		CreatedAt:  rec.CreatedAt,
	}
}

func mcpScopesOf(ctx context.Context) ([]string, bool) {
	sc, ok := ctx.Value(mcpScopesKey{}).([]string)
	return sc, ok
}

func mcpKeyHasScope(ctx context.Context, need string) bool {
	scopes, ok := mcpScopesOf(ctx)
	if !ok {
		return true
	}
	for _, s := range scopes {
		if s == need {
			return true
		}
	}
	return false
}

func mcpAllowedDataset(ctx context.Context, datasetID string) bool {
	scopes, ok := mcpScopesOf(ctx)
	if !ok {
		return true
	}
	hasDatasetRestriction := false
	for _, s := range scopes {
		if ds, ok := strings.CutPrefix(s, fgauth.ScopeDatasetPrefix); ok && ds != "" {
			hasDatasetRestriction = true
			if ds == datasetID {
				return true
			}
		}
	}
	return !hasDatasetRestriction
}

func (p *Panel) handleMCPKeysList(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.pluginGuard(w, r, s, "mcp") {
		return
	}
	if p.cfg.Tokens == nil {
		writeJSON(w, http.StatusOK, map[string]any{"keys": []mcpKeyView{}})
		return
	}
	recs, err := p.cfg.Tokens.ListTokens(r.Context(), activeTenantID(r.Context()))
	if err != nil {
		coreErr(w, err)
		return
	}
	views := make([]mcpKeyView, 0, len(recs))
	for _, rec := range recs {
		views = append(views, tokenRecordToView(rec, "", ""))
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": views})
}

func (p *Panel) handleMCPKeyCreate(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.pluginGuard(w, r, s, "mcp") {
		return
	}
	if p.cfg.Tokens == nil {
		writeErr(w, http.StatusNotImplemented, "tokens_unavailable", "API token storage is not configured.")
		return
	}
	var body struct {
		Name          string   `json:"name"`
		Scopes        []string `json:"scopes"`
		AllowPII      *bool    `json:"allowPii"`
		ExpiresInDays int      `json:"expiresInDays"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len(name) > 80 {
		writeFieldErrs(w, map[string]string{"name": "required (1-80 characters)"})
		return
	}
	seen := map[string]bool{}
	var scopes []string
	for _, raw := range body.Scopes {
		sc := strings.TrimSpace(raw)
		if sc == "" || seen[sc] {
			continue
		}
		if !isValidMCPScope(sc) {
			writeFieldErrs(w, map[string]string{"scopes": "invalid"})
			return
		}
		seen[sc] = true
		scopes = append(scopes, sc)
	}
	if body.AllowPII != nil {
		if *body.AllowPII {
			if len(scopes) == 0 {
				scopes = append(scopes, fgauth.ScopeRecordsRead)
			}
			if !contains(scopes, fgauth.ScopePIIRead) {
				scopes = append(scopes, fgauth.ScopePIIRead)
			}
		} else if contains(scopes, fgauth.ScopePIIRead) {
			writeFieldErrs(w, map[string]string{"scopes": "pii.read requires explicit opt-in"})
			return
		}
	}
	if len(scopes) == 0 {
		scopes = []string{fgauth.ScopeRecordsRead}
	}
	if contains(scopes, fgauth.ScopePIIRead) && !p.roleHasAnyPII(r.Context(), s.Role) {
		writeErr(w, http.StatusForbidden, "forbidden", "Your role cannot grant pii.read.")
		return
	}
	days := body.ExpiresInDays
	if days <= 0 {
		days = 90
	}
	if days > 365 {
		writeFieldErrs(w, map[string]string{"expiresInDays": "max 365"})
		return
	}
	now := time.Now().UTC()
	userID := s.UserID
	if userID == "" {
		userID = s.Username
	}
	rec, issued, err := p.cfg.Tokens.CreateToken(r.Context(), activeTenantID(r.Context()), userID, name, scopes, now.AddDate(0, 0, days))
	if err != nil {
		coreErr(w, err)
		return
	}
	ending := issued.Raw
	if len(ending) > 4 {
		ending = ending[len(ending)-4:]
	}
	view := tokenRecordToView(rec, issued.DisplayPrefix, ending)
	view.Role = s.Role
	if s.Name != "" {
		view.Owner = s.Name
	}
	writeJSON(w, http.StatusCreated, map[string]any{"key": view, "token": issued.Raw})
}

func (p *Panel) handleMCPKeyRevoke(w http.ResponseWriter, r *http.Request, s meta.Session) {
	if !p.pluginGuard(w, r, s, "mcp") {
		return
	}
	if p.cfg.Tokens == nil {
		writeErr(w, http.StatusNotImplemented, "tokens_unavailable", "API token storage is not configured.")
		return
	}
	if err := p.cfg.Tokens.RevokeToken(r.Context(), activeTenantID(r.Context()), r.PathValue("id")); err != nil {
		if errors.Is(err, fgauth.ErrTokenNotFound) {
			writeErr(w, http.StatusNotFound, "not_found", "API key not found.")
			return
		}
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (p *Panel) roleHasAnyPII(ctx context.Context, role string) bool {
	if p.Can(ctx, role, "*", "pii") {
		return true
	}
	for _, g := range p.grantsFor(ctx, role) {
		for _, a := range g {
			if a == "pii" || a == "*" {
				return true
			}
		}
	}
	return false
}
