package panel

import (
	"net/http"
	"strings"
)

// TenantHeader carries the tenant a panel page was rendered for.
const TenantHeader = "X-Adminity-Tenant"

// recordMutationRoute reports whether an API route pattern writes records of a collection.
func recordMutationRoute(pattern string) bool {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok || method == http.MethodGet || method == http.MethodHead {
		return false
	}
	_, rest, ok := strings.Cut(path, "/api/resources/{dataset}/{collection}/")
	if !ok {
		return false
	}
	switch {
	case rest == "records", rest == "records/{id}", rest == "bulk", rest == "import.csv":
		return true
	case rest == "actions/{name}", rest == "records/{id}/actions/{name}", rest == "bulk-actions/{name}":
		return true
	}
	return false
}

// checkExpectedTenant rejects a cookie-session write whose page was rendered for another tenant
// (Tungsten alpha.57: an open form saved into the organization switched to in another tab).
// The panel UI sends the tenant it displays in X-Adminity-Tenant. A missing header is rejected
// too, because a stale page cannot be told apart from a client that omits it.
// MCP bearer tokens carry their own tenant and never reach this check.
func (p *Panel) checkExpectedTenant(w http.ResponseWriter, r *http.Request, pattern string) bool {
	if p.cfg.Tenancy == nil || !recordMutationRoute(pattern) {
		return true
	}
	current, ok := CurrentTenant(r.Context())
	if !ok {
		return true
	}
	if expected := strings.TrimSpace(r.Header.Get(TenantHeader)); expected != current.ID {
		writeErr(w, http.StatusConflict, "tenant_changed", "The active organization changed. Reload the page and try again.")
		return false
	}
	return true
}
