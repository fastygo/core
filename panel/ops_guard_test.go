package panel_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"
)

// TestPlatformRoutesRequireOps walks every route classified as platform-only in Panel
// and verifies that an org-scoped admin receives 403 Forbidden while a platform operator
// (ops) is not rejected with 403.
func TestPlatformRoutesRequireOps(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	if _, err := svc.CreateDataset(ctx, domain.OfflinePrincipal{}, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")
	c, p, env := newTestPanel(t, svc, m, panel.Config{Media: st, Dev: true})
	p.SetPIIUnflag(panel.PIIUnflag{
		Pending: func(context.Context) ([]string, error) { return []string{}, nil },
		Apply:   func(context.Context, panel.Session) error { return nil },
	})
	if _, err := env.users.UpsertUser(ctx, "ops@example.com", "platform_ops", "ops,admin", "Pass!1234"); err != nil {
		t.Fatal(err)
	}
	if err := m.PutUser(ctx, "platform_ops", "Platform Ops", "ops,admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.users.UpsertUser(ctx, "orgadmin@example.com", "org_admin", "admin", "Pass!1234"); err != nil {
		t.Fatal(err)
	}
	if err := m.PutUser(ctx, "org_admin", "Org Admin", "admin"); err != nil {
		t.Fatal(err)
	}

	routes := p.PlatformRoutes()
	if len(routes) < 8 {
		t.Fatalf("expected at least 8 platform routes, got %d", len(routes))
	}

	for _, rt := range routes {
		path := pathParam.ReplaceAllString(rt.Path, "guard")
		var body any
		if rt.Method == http.MethodPut || rt.Method == http.MethodPost {
			body = map[string]any{"label": "Guard", "grants": map[string][]string{"*": {"read"}}}
		}

		// Org admin must get 403 on every platform route.
		c.login("org_admin", "Pass!1234")
		if rec, _ := c.do("POST", "/admin/api/auth/confirm", map[string]string{"password": "Pass!1234"}); rec.Code != http.StatusOK { t.Fatalf("confirm: %d", rec.Code) }
		recOrg, outOrg := c.do(rt.Method, path, body)
		if recOrg.Code != http.StatusForbidden {
			t.Errorf("org admin %s %s: status = %d (want 403), body = %v", rt.Method, rt.Path, recOrg.Code, outOrg)
		}

		// Platform operator (ops) must not get 403.
		c.login("platform_ops", "Pass!1234")
		if rec, _ := c.do("POST", "/admin/api/auth/confirm", map[string]string{"password": "Pass!1234"}); rec.Code != http.StatusOK { t.Fatalf("confirm: %d", rec.Code) }
		recOps, outOps := c.do(rt.Method, path, body)
		if recOps.Code == http.StatusForbidden {
			t.Errorf("ops %s %s: unexpectedly got 403, body = %v", rt.Method, rt.Path, outOps)
		}
	}
}

// TestOpsVsOrgAdminIsolation verifies that an org-a admin cannot list, impersonate, or edit
// org-b users or ops users, cannot assign the ops role, and cannot access org-b via MCP,
// while ops can manage all users, roles, and impersonation across organizations.
func TestOpsVsOrgAdminIsolation(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	if _, err := svc.CreateDataset(ctx, domain.OfflinePrincipal{}, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")
	memberships := map[string][]string{
		"ops_user": {"org-a", "org-b"},
		"admin_a":  {"org-a"},
		"alice_a":  {"org-a"},
		"bob_b":    {"org-b"},
	}
	tenants := map[string]panel.Tenant{
		"org-a": {ID: "org-a", Name: "Org A"},
		"org-b": {ID: "org-b", Name: "Org B"},
	}
	tenancy := &panel.Tenancy{
		Label:  "Organization",
		Column: "team_id",
		All: func(context.Context) []panel.Tenant {
			return []panel.Tenant{tenants["org-a"], tenants["org-b"]}
		},
		Of: func(_ context.Context, s meta.Session) []panel.Tenant {
			var out []panel.Tenant
			for _, id := range memberships[s.Username] {
				out = append(out, tenants[id])
			}
			return out
		},
	}

	c, _, env := newTestPanel(t, svc, m, panel.Config{Media: st, Dev: true, Tenancy: tenancy})
	for _, u := range []struct{ user, email, name, role string }{
		{"ops_user", "ops@example.com", "Ops User", "ops,admin"},
		{"admin_a", "admina@example.com", "Admin A", "admin"},
		{"alice_a", "alicea@example.com", "Alice A", "editor"},
		{"bob_b", "bobb@example.com", "Bob B", "editor"},
	} {
		if _, err := env.users.UpsertUser(ctx, u.email, u.user, u.role, "Pass!1234"); err != nil {
			t.Fatal(err)
		}
		if err := m.PutUser(ctx, u.user, u.name, u.role); err != nil {
			t.Fatal(err)
		}
	}

	// Sign in as org-a admin.
	c.login("admin_a", "Pass!1234")
	if rec, _ := c.do("POST", "/admin/api/auth/confirm", map[string]string{"password": "Pass!1234"}); rec.Code != http.StatusOK { t.Fatalf("confirm: %d", rec.Code) }

	// 1. GET /api/roles: admin_a sees only org-a non-ops users and no ops role.
	rec, out := c.do("GET", "/admin/api/roles", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin_a GET /api/roles: %d %v", rec.Code, out)
	}
	if canManage, _ := out["canManageRoles"].(bool); canManage {
		t.Fatalf("admin_a canManageRoles = true, want false")
	}
	usersRaw, _ := json.Marshal(out["users"])
	if strings.Contains(string(usersRaw), "bob_b") {
		t.Fatalf("admin_a saw org-b user bob_b in /api/roles: %s", usersRaw)
	}
	if strings.Contains(string(usersRaw), "ops_user") {
		t.Fatalf("admin_a saw ops_user in /api/roles: %s", usersRaw)
	}
	if !strings.Contains(string(usersRaw), "alice_a") {
		t.Fatalf("admin_a did not see own-org user alice_a in /api/roles: %s", usersRaw)
	}
	rolesRaw, _ := json.Marshal(out["roles"])
	if strings.Contains(string(rolesRaw), `"name":"ops"`) {
		t.Fatalf("admin_a saw ops role in /api/roles: %s", rolesRaw)
	}

	// 2. PUT /api/users: admin_a cannot edit bob_b, cannot edit ops_user, cannot assign ops.
	rec, _ = c.do("PUT", "/admin/api/users/bob_b", map[string]any{"name": "Bob B", "roles": []string{"viewer"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("admin_a edit bob_b: status = %d, want 403", rec.Code)
	}
	rec, _ = c.do("PUT", "/admin/api/users/ops_user", map[string]any{"name": "Ops User", "roles": []string{"viewer"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("admin_a edit ops_user: status = %d, want 403", rec.Code)
	}
	rec, _ = c.do("PUT", "/admin/api/users/alice_a", map[string]any{"name": "Alice A", "roles": []string{"ops"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("admin_a assign ops to alice_a: status = %d, want 403", rec.Code)
	}
	// admin_a CAN edit own-org member alice_a.
	rec, _ = c.do("PUT", "/admin/api/users/alice_a", map[string]any{"name": "Alice A", "roles": []string{"viewer"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("admin_a edit own-org alice_a: status = %d, want 200", rec.Code)
	}

	// 3. Impersonate: admin_a lists only org-a non-ops users; cannot impersonate bob_b or ops_user.
	rec, out = c.do("GET", "/admin/api/plugins/impersonate", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin_a GET impersonate: %d %v", rec.Code, out)
	}
	impRaw, _ := json.Marshal(out["users"])
	if strings.Contains(string(impRaw), "bob_b") || strings.Contains(string(impRaw), "ops_user") {
		t.Fatalf("admin_a impersonate list leaked cross-org/ops users: %s", impRaw)
	}
	rec, _ = c.do("POST", "/admin/api/plugins/impersonate", map[string]string{"username": "bob_b"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("admin_a impersonate bob_b: status = %d, want 403", rec.Code)
	}
	rec, _ = c.do("POST", "/admin/api/plugins/impersonate", map[string]string{"username": "ops_user"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("admin_a impersonate ops_user: status = %d, want 403", rec.Code)
	}

	// 4. Org-scoped backups and settings work for admin_a.
	rec, _ = c.do("GET", "/admin/api/settings", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin_a GET /api/settings: status = %d, want 200", rec.Code)
	}
	rec, _ = c.do("GET", "/admin/api/plugins/backups", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin_a GET /api/plugins/backups: status = %d, want 200", rec.Code)
	}

	// 5. MCP: admin_a cannot target org-b via /mcp.
	mcpReqBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "records.list",
			"arguments": map[string]any{"datasetId": "sales", "collection": "contacts"},
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(mcpReqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", c.csrf)
	req.Header.Set("X-Adminity-Tenant", "org-b")
	for _, ck := range c.allCookies() {
		req.AddCookie(ck)
	}
	mrec := httptest.NewRecorder()
	c.h.ServeHTTP(mrec, req)
	if mrec.Code != http.StatusConflict {
		t.Fatalf("admin_a POST /mcp with X-Adminity-Tenant org-b: status = %d, want 409", mrec.Code)
	}

	// 6. ops_user can see all users, edit roles, assign ops, and impersonate bob_b across orgs.
	c.login("ops_user", "Pass!1234")
	if rec, _ := c.do("POST", "/admin/api/auth/confirm", map[string]string{"password": "Pass!1234"}); rec.Code != http.StatusOK { t.Fatalf("confirm: %d", rec.Code) }
	rec, out = c.do("GET", "/admin/api/roles", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("ops_user GET /api/roles: %d %v", rec.Code, out)
	}
	opsUsersRaw, _ := json.Marshal(out["users"])
	if !strings.Contains(string(opsUsersRaw), "bob_b") || !strings.Contains(string(opsUsersRaw), "alice_a") {
		t.Fatalf("ops_user did not see users across orgs: %s", opsUsersRaw)
	}
	rec, _ = c.do("PUT", "/admin/api/roles/auditor", map[string]any{"label": "Auditor", "grants": map[string][]string{"*": {"read"}}})
	if rec.Code != http.StatusOK {
		t.Fatalf("ops_user PUT /api/roles/auditor: status = %d, want 200", rec.Code)
	}
	rec, _ = c.do("POST", "/admin/api/plugins/impersonate", map[string]string{"username": "bob_b"})
	if rec.Code != http.StatusOK {
		t.Fatalf("ops_user impersonate bob_b: status = %d, want 200", rec.Code)
	}
}
