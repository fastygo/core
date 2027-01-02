package panel_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

// staleFixture is a column-tenancy panel with organizations alpha and beta.
type staleFixture struct {
	c   *client
	p   *panel.Panel
	env *testAuthEnv
}

func newStaleFixture(t *testing.T) *staleFixture {
	t.Helper()
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	if _, err := svc.CreateDataset(ctx, domain.OfflinePrincipal{}, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")
	c, p, env := newTestPanel(t, svc, m, panel.Config{
		Media: st,
		Dev:   true,
		Tenancy: &panel.Tenancy{
			Column: "team_id",
			Of: func(_ context.Context, _ meta.Session) []panel.Tenant {
				return []panel.Tenant{{ID: "alpha", Name: "Alpha"}, {ID: "beta", Name: "Beta"}}
			},
		},
	})
	c.login("admin", "admin@123")
	c.raw = true
	return &staleFixture{c: c, p: p, env: env}
}

// send issues a request with explicit headers, bypassing the UI preconditions of the test client.
func (f *staleFixture) send(t *testing.T, method, path string, body any, headers map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var rd *strings.Reader
	b, _ := json.Marshal(body)
	rd = strings.NewReader(string(b))
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	for _, ck := range f.c.cookies {
		if ck != nil && ck.MaxAge >= 0 && ck.Value != "" {
			req.AddCookie(ck)
		}
	}
	req.Header.Set("X-CSRF-Token", f.c.csrf)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.c.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func errCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func (f *staleFixture) tenantHeader() map[string]string {
	return map[string]string{panel.TenantHeader: cookieTenantID(f.c.h, f.c.allCookies())}
}

func (f *staleFixture) withTenant(h map[string]string) map[string]string {
	for k, v := range f.tenantHeader() {
		h[k] = v
	}
	return h
}

func (f *staleFixture) confirm(t *testing.T) {
	t.Helper()
	if rec, _ := f.send(t, "POST", "/admin/api/auth/confirm", map[string]string{"password": "admin@123"}, f.tenantHeader()); rec.Code != 200 {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body)
	}
}

func (f *staleFixture) switchTo(t *testing.T, id string) {
	t.Helper()
	if rec, _ := f.send(t, "POST", "/admin/api/tenant", map[string]string{"id": id}, nil); rec.Code != 200 {
		t.Fatalf("switch to %s: %d %s", id, rec.Code, rec.Body)
	}
}

func (f *staleFixture) titles(t *testing.T, tenant string) string {
	t.Helper()
	rec, _ := f.send(t, "GET", "/admin/api/resources/sales/contacts/records", nil, map[string]string{"X-Adminity-Tenant": tenant})
	if rec.Code != 200 {
		t.Fatalf("list %s: %d %s", tenant, rec.Code, rec.Body)
	}
	return rec.Body.String()
}

func TestColumnTenancyRejectsStaleFormAfterTenantSwitch(t *testing.T) {
	f := newStaleFixture(t)
	deals := "/admin/api/resources/sales/contacts"

	// A form opened in alpha creates a record while the session is still in alpha.
	rec, created := f.send(t, "POST", deals+"/records", map[string]any{"data": map[string]any{"name": "Opened in alpha"}}, map[string]string{"X-Adminity-Tenant": "alpha"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create in alpha: %d %s", rec.Code, rec.Body)
	}
	id, _ := created["id"].(string)
	version := created["version"]

	// Another tab switches the session to beta.
	f.switchTo(t, "beta")

	stale := map[string]string{"X-Adminity-Tenant": "alpha"}
	cases := []struct {
		name, method, path string
		body               any
	}{
		{"create", "POST", deals + "/records", map[string]any{"data": map[string]any{"name": "Stale form intended for alpha"}}},
		{"patch", "PATCH", deals + "/records/" + id, map[string]any{"version": version, "data": map[string]any{"name": "Stale edit"}}},
		{"delete", "DELETE", deals + "/records/" + id, nil},
		{"bulk", "POST", deals + "/bulk", map[string]any{"action": "delete", "ids": []string{id}}},
		{"bulk action", "POST", deals + "/bulk-actions/noop", map[string]any{"ids": []string{id}}},
		{"row action", "POST", deals + "/records/" + id + "/actions/noop", map[string]any{}},
		{"header action", "POST", deals + "/actions/noop", map[string]any{}},
	}
	for _, tc := range cases {
		rec, out := f.send(t, tc.method, tc.path, tc.body, stale)
		if rec.Code != http.StatusConflict || errCode(out) != "tenant_changed" {
			t.Errorf("stale %s: %d %s, want 409 tenant_changed", tc.name, rec.Code, rec.Body)
		}
		// A cookie-session write without the header cannot prove which tenant its page showed.
		rec, out = f.send(t, tc.method, tc.path, tc.body, nil)
		if rec.Code != http.StatusConflict || errCode(out) != "tenant_changed" {
			t.Errorf("%s without tenant header: %d %s, want 409 tenant_changed", tc.name, rec.Code, rec.Body)
		}
	}
	if strings.Contains(f.titles(t, "beta"), "Stale form") {
		t.Fatal("stale alpha form was saved into beta")
	}
	if !strings.Contains(f.titles(t, "alpha"), "Opened in alpha") || strings.Contains(f.titles(t, "alpha"), "Stale edit") {
		t.Fatalf("alpha record changed by a stale request: %s", f.titles(t, "alpha"))
	}

	// The page rendered for the current tenant still writes.
	rec, _ = f.send(t, "POST", deals+"/records", map[string]any{"data": map[string]any{"name": "Fresh in beta"}}, map[string]string{"X-Adminity-Tenant": "beta"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create in beta with matching header: %d %s", rec.Code, rec.Body)
	}
}

func TestMCPTokenWritesDoNotNeedTenantHeader(t *testing.T) {
	f := newStaleFixture(t)
	f.c.raw = false
	rec, created := f.c.do("POST", "/admin/api/plugins/mcp/keys", map[string]any{
		"name": "writer", "scopes": []string{"records.read", "records.write"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create key: %d %s", rec.Code, rec.Body)
	}
	token, _ := created["token"].(string)
	f.switchTo(t, "beta")
	w := mcpBearerPost(t, f.p.MCPHandler(), token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"records.create","arguments":{"datasetId":"sales","collection":"contacts","data":{"name":"Token write without header"}}}}`)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"error"`) || !strings.Contains(w.Body.String(), "Token write without header") {
		t.Fatalf("token create without tenant header: %d %s", w.Code, w.Body)
	}
}

func TestStaleRoleUpdateDoesNotRestoreRevokedPermissions(t *testing.T) {
	f := newStaleFixture(t)
	f.confirm(t)
	_, roles := f.send(t, "GET", "/admin/api/roles", nil, nil)
	var staleTag string
	var staleGrants any
	for _, it := range roles["roles"].([]any) {
		r := it.(map[string]any)
		if r["name"] == "editor" {
			staleTag, _ = r["etag"].(string)
			staleGrants = r["grants"]
		}
	}
	if staleTag == "" || staleGrants == nil {
		t.Fatalf("roles list has no editor etag: %v", roles)
	}

	// Admin B revokes delete and export from editor.
	_, roles = f.send(t, "GET", "/admin/api/roles", nil, nil)
	rec, _ := f.send(t, "PUT", "/admin/api/roles/editor", map[string]any{"label": "Editor", "grants": map[string][]string{"*": {"read", "create", "update"}}}, f.withTenant(map[string]string{"If-Match": `"` + staleTag + `"`}))
	if rec.Code != 200 {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
	}

	// Admin A saves the stale page, which still carries the old grants.
	staleBody := map[string]any{"label": "Editor renamed", "grants": staleGrants}
	rec, out := f.send(t, "PUT", "/admin/api/roles/editor", staleBody, f.withTenant(map[string]string{"If-Match": `"` + staleTag + `"`}))
	if rec.Code != http.StatusConflict || errCode(out) != "version_conflict" {
		t.Fatalf("stale role update: %d %s, want 409 version_conflict", rec.Code, rec.Body)
	}
	// The audit reproduction sends no If-Match at all.
	rec, out = f.send(t, "PUT", "/admin/api/roles/editor", staleBody, f.tenantHeader())
	if rec.Code != http.StatusConflict || errCode(out) != "version_conflict" {
		t.Fatalf("stale role update without If-Match: %d %s, want 409 version_conflict", rec.Code, rec.Body)
	}
	_, roles = f.send(t, "GET", "/admin/api/roles", nil, nil)
	for _, it := range roles["roles"].([]any) {
		r := it.(map[string]any)
		if r["name"] == "editor" {
			g, _ := json.Marshal(r["grants"])
			if strings.Contains(string(g), "delete") || strings.Contains(string(g), "export") || r["label"] != "Editor" {
				t.Fatalf("stale save restored revoked permissions: %s", g)
			}
			// A fresh page can still save.
			rec, _ = f.send(t, "PUT", "/admin/api/roles/editor", map[string]any{"label": "Editor fresh", "grants": r["grants"]}, f.withTenant(map[string]string{"If-Match": r["etag"].(string)}))
			if rec.Code != 200 {
				t.Fatalf("fresh role update: %d %s", rec.Code, rec.Body)
			}
		}
	}
	// Creating a new role needs no If-Match.
	rec, _ = f.send(t, "PUT", "/admin/api/roles/auditor", map[string]any{"label": "Auditor", "grants": map[string][]string{"*": {"read"}}}, f.tenantHeader())
	if rec.Code != 200 {
		t.Fatalf("create role: %d %s", rec.Code, rec.Body)
	}
}

func TestStaleUserUpdateDoesNotRestoreRevokedRole(t *testing.T) {
	f := newStaleFixture(t)
	f.confirm(t)
	userTag := func() (string, string) {
		_, roles := f.send(t, "GET", "/admin/api/roles", nil, nil)
		for _, it := range roles["users"].([]any) {
			u := it.(map[string]any)
			if u["username"] == "editor" {
				tag, _ := u["etag"].(string)
				role, _ := u["role"].(string)
				return tag, role
			}
		}
		t.Fatal("editor user missing")
		return "", ""
	}
	staleTag, role := userTag()
	if staleTag == "" || role != "editor" {
		t.Fatalf("editor user etag %q role %q", staleTag, role)
	}
	rec, _ := f.send(t, "PUT", "/admin/api/users/editor", map[string]any{"name": "Editor", "role": "viewer"}, f.withTenant(map[string]string{"If-Match": staleTag}))
	if rec.Code != 200 {
		t.Fatalf("demote editor: %d %s", rec.Code, rec.Body)
	}
	staleBody := map[string]any{"name": "Editor renamed", "role": "editor"}
	rec, out := f.send(t, "PUT", "/admin/api/users/editor", staleBody, f.withTenant(map[string]string{"If-Match": staleTag}))
	if rec.Code != http.StatusConflict || errCode(out) != "version_conflict" {
		t.Fatalf("stale user update: %d %s, want 409 version_conflict", rec.Code, rec.Body)
	}
	rec, out = f.send(t, "PUT", "/admin/api/users/editor", staleBody, f.tenantHeader())
	if rec.Code != http.StatusConflict || errCode(out) != "version_conflict" {
		t.Fatalf("stale user update without If-Match: %d %s, want 409 version_conflict", rec.Code, rec.Body)
	}
	tag, role := userTag()
	if role != "viewer" {
		t.Fatalf("stale save restored role %q", role)
	}
	rec, _ = f.send(t, "PUT", "/admin/api/users/editor", map[string]any{"name": "Editor fresh", "role": "viewer"}, f.withTenant(map[string]string{"If-Match": tag}))
	if rec.Code != 200 {
		t.Fatalf("fresh user update: %d %s", rec.Code, rec.Body)
	}
}

func TestCookieMCPRequiresTenantHeaderAfterSwitch(t *testing.T) {
	f := newStaleFixture(t)
	f.confirm(t)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"records.create","arguments":{"datasetId":"sales","collection":"contacts","data":{"name":"Cookie MCP stale"}}}}`
	post := func(headers map[string]string) (*httptest.ResponseRecorder, string) {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for _, ck := range f.c.allCookies() {
			if ck != nil && ck.MaxAge >= 0 && ck.Value != "" {
				req.AddCookie(ck)
			}
		}
		req.Header.Set("X-CSRF-Token", f.c.csrf)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		f.c.h.ServeHTTP(rec, req)
		return rec, rec.Body.String()
	}
	f.switchTo(t, "beta")
	rec, text := post(map[string]string{panel.TenantHeader: "alpha"})
	if rec.Code != http.StatusConflict || !strings.Contains(text, "tenant_changed") || !strings.Contains(text, "The organization changed in another tab. Reload the page.") {
		t.Fatalf("stale cookie MCP write: %d %s", rec.Code, text)
	}
	rec, text = post(nil)
	if rec.Code != http.StatusConflict || !strings.Contains(text, "tenant_changed") {
		t.Fatalf("cookie MCP write without header: %d %s", rec.Code, text)
	}
	if strings.Contains(f.titles(t, "beta"), "Cookie MCP stale") {
		t.Fatal("stale cookie MCP write landed in beta")
	}
	rec, text = post(map[string]string{panel.TenantHeader: "beta"})
	if rec.Code != http.StatusOK || strings.Contains(text, `"error"`) {
		t.Fatalf("cookie MCP write with current tenant: %d %s", rec.Code, text)
	}
}

func TestIfMatchStarDoesNotSkipRoleOrUserVersion(t *testing.T) {
	f := newStaleFixture(t)
	f.confirm(t)
	for _, path := range []string{"/admin/api/roles/editor", "/admin/api/users/editor"} {
		body := map[string]any{"label": "Editor", "grants": map[string][]string{"*": {"read"}}}
		if strings.Contains(path, "/users/") {
			body = map[string]any{"name": "Editor", "role": "editor"}
		}
		rec, out := f.send(t, "PUT", path, body, f.withTenant(map[string]string{"If-Match": "*"}))
		if rec.Code != http.StatusConflict || errCode(out) != "version_conflict" {
			t.Errorf("PUT %s with If-Match *: %d %s, want 409 version_conflict", path, rec.Code, rec.Body)
		}
	}
}

func TestRoleDeleteRequiresIfMatch(t *testing.T) {
	f := newStaleFixture(t)
	f.confirm(t)
	rec, _ := f.send(t, "PUT", "/admin/api/roles/temp_role", map[string]any{"label": "Temp", "grants": map[string][]string{"*": {"read"}}}, f.tenantHeader())
	if rec.Code != 200 {
		t.Fatalf("create role: %d %s", rec.Code, rec.Body)
	}
	_, roles := f.send(t, "GET", "/admin/api/roles", nil, nil)
	tag := ""
	for _, it := range roles["roles"].([]any) {
		r := it.(map[string]any)
		if r["name"] == "temp_role" {
			tag, _ = r["etag"].(string)
		}
	}
	if tag == "" {
		t.Fatal("temp role etag missing")
	}
	rec, out := f.send(t, "DELETE", "/admin/api/roles/temp_role", nil, f.tenantHeader())
	if rec.Code != http.StatusConflict || errCode(out) != "version_conflict" {
		t.Fatalf("delete without If-Match: %d %s", rec.Code, rec.Body)
	}
	rec, out = f.send(t, "DELETE", "/admin/api/roles/temp_role", nil, f.withTenant(map[string]string{"If-Match": "*"}))
	if rec.Code != http.StatusConflict || errCode(out) != "version_conflict" {
		t.Fatalf("delete with If-Match *: %d %s", rec.Code, rec.Body)
	}
	rec, _ = f.send(t, "DELETE", "/admin/api/roles/temp_role", nil, f.withTenant(map[string]string{"If-Match": tag}))
	if rec.Code != 200 && rec.Code != 204 {
		t.Fatalf("delete with current If-Match: %d %s", rec.Code, rec.Body)
	}
}
