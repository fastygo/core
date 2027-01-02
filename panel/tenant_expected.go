package panel

import (
	"net/http"
	"strings"
)

// TenantHeader carries the tenant a panel page was rendered for.
const TenantHeader = "X-Adminity-Tenant"

// TenantChangedMessage is returned with 409 tenant_changed. It is explicit so a tab
// still running an older UI bundle, which shows the server message, tells the user what to do.
const TenantChangedMessage = "The organization changed in another tab. Reload the page."

// tenantHeaderExempt lists the unsafe routes that accept a request without X-Adminity-Tenant.
// Every other POST, PUT, PATCH or DELETE on a cookie session must name the tenant its page
// was rendered for. Keys are "METHOD <panel path>/api/...".
var tenantHeaderExempt = map[string]string{
	// Sign-in happens before any panel page exists, so there is no rendered tenant to send.
	"POST /api/auth/login": "login",
	// The second sign-in step (TOTP) also runs before the panel is rendered.
	"POST /api/auth/two-factor-challenge": "login",
	// Password reset is requested and completed from the signed-out screens.
	"POST /api/auth/forgot-password": "login",
	"POST /api/auth/reset-password":  "login",
	// Sign-out ends the session; it writes no tenant data, and a stale tab must still be able to leave.
	"POST /api/auth/logout": "logout",
	// The noscript tenant switcher is a plain HTML form, which cannot set request headers.
	// It only changes which tenant the session uses; the target is still checked for membership.
	"POST /api/tenant": "tenant switch",
}

// TenantHeaderExempt reports whether an unsafe route may omit X-Adminity-Tenant, with the reason.
// path is the route pattern path including the panel base path.
func (p *Panel) TenantHeaderExempt(method, path string) (string, bool) {
	rel := strings.TrimPrefix(path, p.cfg.Path)
	reason, ok := tenantHeaderExempt[method+" "+rel]
	return reason, ok
}

func unsafeMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// expectedTenantMatches reports whether a cookie-session request names the session's current tenant.
// When tenancy is disabled there is no tenant to confuse, so every request matches.
func (p *Panel) expectedTenantMatches(r *http.Request) bool {
	if p.cfg.Tenancy == nil {
		return true
	}
	current, ok := CurrentTenant(r.Context())
	if !ok {
		return true
	}
	return strings.TrimSpace(r.Header.Get(TenantHeader)) == current.ID
}

// checkExpectedTenant rejects a cookie-session write whose page was rendered for another tenant
// (Tungsten alpha.57: an open form saved into the organization switched to in another tab).
// The panel UI sends the tenant it displays in X-Adminity-Tenant. A missing header is rejected
// too, because a stale page cannot be told apart from a client that omits it.
// Every unsafe method is checked unless the route is in tenantHeaderExempt.
// MCP bearer tokens carry their own tenant and never reach this check.
func (p *Panel) checkExpectedTenant(w http.ResponseWriter, r *http.Request, pattern string) bool {
	method, path, _ := strings.Cut(pattern, " ")
	if !unsafeMethod(r.Method) || !unsafeMethod(method) {
		return true
	}
	if _, exempt := p.TenantHeaderExempt(method, path); exempt {
		return true
	}
	if !p.expectedTenantMatches(r) {
		writeErr(w, http.StatusConflict, "tenant_changed", TenantChangedMessage)
		return false
	}
	return true
}

// RegisteredRoute is one route of the panel API, including module routes registered with HandleAPI.
type RegisteredRoute struct {
	Method string
	Path   string // pattern path including the panel base path
	Module string
}

// RegisteredRoutes lists the routes recorded for OpenAPI and the contract, so a guard test
// can walk every route of the assembled panel.
func (p *Panel) RegisteredRoutes() []RegisteredRoute {
	out := make([]RegisteredRoute, 0, len(p.apiRoutes)+1)
	for _, rt := range p.apiRoutes {
		out = append(out, RegisteredRoute{Method: rt.method, Path: rt.path, Module: rt.module})
	}
	out = append(out, RegisteredRoute{Method: http.MethodPost, Path: MCPPath, Module: "mcp"})
	return out
}
