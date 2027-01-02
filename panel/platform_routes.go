package panel

import "strings"

// builtinPlatformRoutes lists panel routes that affect the entire installation and
// therefore require the "ops" platform operator role (never merely org-scoped "admin").
var builtinPlatformRoutes = map[string]string{
	"PUT /api/roles/{name}":                        "Global role definitions apply across all organizations.",
	"DELETE /api/roles/{name}":                     "Deleting a global role affects all organizations.",
	"GET /api/plugins/queue":                       "Queue monitor inspects installation-wide background jobs.",
	"POST /api/plugins/queue/{dataset}/{id}/retry": "Retrying dead jobs operates on the installation queue.",
	"POST /api/plugins/queue/retry-all":            "Retrying all dead jobs operates on the installation queue.",
	"DELETE /api/plugins/queue/{dataset}/{id}":     "Dismissing dead jobs operates on the installation queue.",
	"GET /api/plugins/health":                      "System health exposes host, database and runtime diagnostics.",
	"GET /api/plugins/logs":                        "Log viewer exposes installation operational logs.",
	"GET /api/pii/unflag":                          "Pending PII removals apply to the installation schema.",
	"POST /api/pii/unflag":                         "Applying PII removals mutates the installation schema.",
}

// MarkPlatformRoute registers a module or custom route as platform-only (ops role required).
// Path may be given with or without the panel base path prefix.
func (p *Panel) MarkPlatformRoute(method, path, reason string) {
	rel := strings.TrimPrefix(strings.TrimSpace(path), p.cfg.Path)
	key := strings.ToUpper(strings.TrimSpace(method)) + " " + rel
	if reason == "" {
		reason = "Platform-wide operation requires ops role."
	}
	p.mu.Lock()
	if p.platformRoutes == nil {
		p.platformRoutes = map[string]string{}
	}
	p.platformRoutes[key] = reason
	p.mu.Unlock()
}

// IsPlatformRoute reports whether method + path is classified as a platform-only route
// requiring the ops role.
func (p *Panel) IsPlatformRoute(method, path string) (string, bool) {
	rel := strings.TrimPrefix(strings.TrimSpace(path), p.cfg.Path)
	key := strings.ToUpper(strings.TrimSpace(method)) + " " + rel
	if reason, ok := builtinPlatformRoutes[key]; ok {
		return reason, true
	}
	p.mu.Lock()
	reason, ok := p.platformRoutes[key]
	p.mu.Unlock()
	return reason, ok
}

// PlatformRoutes returns every registered route of the assembled panel that requires the ops role.
func (p *Panel) PlatformRoutes() []RegisteredRoute {
	all := p.RegisteredRoutes()
	out := make([]RegisteredRoute, 0, len(builtinPlatformRoutes))
	for _, rt := range all {
		if _, ok := p.IsPlatformRoute(rt.Method, rt.Path); ok {
			out = append(out, rt)
		}
	}
	return out
}
