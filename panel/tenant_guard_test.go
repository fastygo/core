package panel_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

var pathParam = regexp.MustCompile(`{[^/}]+}`)

// TestCookieWritesRequireTenantHeader walks every route registered on the core panel,
// including module routes, and checks that a cookie-session POST, PUT, PATCH or DELETE
// without X-Adminity-Tenant is rejected with 409 tenant_changed unless the route is allowlisted.
func TestCookieWritesRequireTenantHeader(t *testing.T) {
	f := newStaleFixture(t)
	f.confirm(t)
	checked := 0
	seenMCP := false
	for _, rt := range f.p.RegisteredRoutes() {
		switch rt.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			continue
		}
		// Earlier routes such as logout end the session, so sign in again for every route.
		f.c.login("admin", "admin@123")
		f.confirm(t)
		path := pathParam.ReplaceAllString(rt.Path, "guard")
		rec, out := f.send(t, rt.Method, path, map[string]any{}, nil)
		rejected := rec.Code == http.StatusConflict && (errCode(out) == "tenant_changed" || strings.Contains(rec.Body.String(), "tenant_changed"))
		_, exempt := f.p.TenantHeaderExempt(rt.Method, rt.Path)
		if rt.Path == panelMCPPath() {
			seenMCP = true
		}
		if exempt {
			if rejected {
				t.Errorf("%s %s is allowlisted but rejected a cookie write without the tenant header: %d %s", rt.Method, rt.Path, rec.Code, rec.Body)
			}
			continue
		}
		checked++
		if !rejected {
			t.Errorf("%s %s accepted a cookie-session write without X-Adminity-Tenant: %d %s", rt.Method, rt.Path, rec.Code, rec.Body)
		}
	}
	if checked < 20 {
		t.Fatalf("guard checked only %d unsafe routes", checked)
	}
	if !seenMCP {
		t.Fatal("POST /mcp is not listed among registered routes")
	}
}

func panelMCPPath() string { return "/mcp" }
