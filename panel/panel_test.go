package panel_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

type client struct {
	t       testing.TB
	h       http.Handler
	cookies map[string]*http.Cookie
	cookie  *http.Cookie
	csrf    string

	user, pass string
	noConfirm  bool
	// raw sends writes exactly as given, without the tenant and If-Match headers a current UI adds.
	raw     bool
	authEnv *testAuthEnv
}

func setup(t testing.TB, dev bool) (*client, *panel.Panel) {
	t.Helper()
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"Anna", "Ivan", "Maria"} {
		if _, err := svc.CreateRecord(ctx, admin, "sales", "contacts", "c"+string(rune('1'+i)), map[string]any{"name": name, "company": "Acme"}); err != nil {
			t.Fatal(err)
		}
	}
	for i, d := range []struct{ title, status, contact string }{{"Website", "open", "c1"}, {"Support plan", "won", "c2"}, {"Rollout", "open", "c1"}} {
		if _, err := svc.CreateRecord(ctx, admin, "sales", "deals", "d"+string(rune('1'+i)), map[string]any{
			"title": d.title, "pipeline": "default", "stage": "new", "status": "open", "contactId": d.contact, "amount": float64(100 * (i + 1)), "lastActivityAt": "2026-12-0" + string(rune('1'+i)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	m := openMeta(t, ":memory:")
	c, p, env := newTestPanel(t, svc, m, panel.Config{Dev: dev, Media: st})
	c.authEnv = env
	return c, p
}

func (c *client) do(method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	c.t.Helper()
	rec, out := c.send(method, path, body)
	// Existing feature tests act as a user who confirms when prompted.
	// Dedicated security tests set noConfirm to observe the server's rejection.
	if !c.noConfirm && rec.Code == http.StatusForbidden && c.user != "" {
		if e, ok := out["error"].(map[string]any); ok && e["code"] == "password_confirmation_required" {
			prefix := path[:strings.Index(path, "/api/")]
			cr, _ := c.send("POST", prefix+"/api/auth/confirm", map[string]string{"password": c.pass})
			if cr.Code == http.StatusOK {
				return c.send(method, path, body)
			}
		}
	}
	return rec, out
}

func (c *client) send(method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, ck := range c.cookies {
		if ck != nil && ck.MaxAge >= 0 && ck.Value != "" {
			req.AddCookie(ck)
		}
	}
	if c.cookie != nil && (c.cookies == nil || c.cookies[c.cookie.Name] == nil) {
		req.AddCookie(c.cookie)
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	if !c.raw && c.user != "" && method != "GET" && method != "HEAD" {
		c.addUIPreconditions(req)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	if c.cookies == nil {
		c.cookies = map[string]*http.Cookie{}
	}
	for _, ck := range rec.Result().Cookies() {
		if ck.MaxAge < 0 || ck.Value == "" {
			delete(c.cookies, ck.Name)
		} else {
			c.cookies[ck.Name] = ck
			if ck.Name == "laravel_session" {
				c.cookie = ck
			}
		}
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func (c *client) login(user, pass string) int {
	c.user, c.pass = user, pass
	rec, out := c.do("POST", "/admin/api/auth/login", map[string]string{"username": user, "password": pass})
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == "laravel_session" {
			c.cookie = ck
		}
	}
	if s, ok := out["csrf"].(string); ok {
		c.csrf = s
	}
	return rec.Code
}

func TestDevLoginAndProductionDisabled(t *testing.T) {
	c, _ := setup(t, true)
	if code := c.login("admin", "wrong"); code != 401 {
		t.Fatalf("wrong password: %d", code)
	}
	if code := c.login("admin", "admin@123"); code != 200 {
		t.Fatalf("dev login: %d", code)
	}
	rec, _ := c.do("GET", "/admin/api/meta", nil)
	if rec.Code != 200 {
		t.Fatalf("meta: %d %s", rec.Code, rec.Body)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self' 'nonce-") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("csp: %s", csp)
	}
	prod, _ := setup(t, false)
	if code := prod.login("admin", "admin@123"); code != 401 {
		t.Fatalf("production must refuse the unseeded dev login, got %d", code)
	}
	anon, _ := setup(t, true)
	if rec, _ := anon.do("GET", "/admin/api/meta", nil); rec.Code != 401 {
		t.Fatalf("anonymous meta: %d", rec.Code)
	}
}

func TestCSRFRequiredForWrites(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	c.csrf = ""
	if rec, _ := c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{"data": map[string]any{"name": "X"}}); rec.Code != 403 {
		t.Fatalf("write without CSRF: %d", rec.Code)
	}
}

func TestSchemaDrivenListSearchTabsSortAndRelations(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	rec, out := c.do("GET", "/admin/api/resources/sales/deals/records?sort=title", nil)
	if rec.Code != 200 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if out["total"].(float64) != 3 {
		t.Fatalf("total %v", out["total"])
	}
	rows := out["records"].([]any)
	first := rows[0].(map[string]any)
	if first["data"].(map[string]any)["title"] != "Rollout" {
		t.Fatalf("sort by title: %v", first)
	}
	res := out["resource"].(map[string]any)
	if res["tabField"] != "status" {
		t.Fatalf("tab field %v", res["tabField"])
	}
	_, out = c.do("GET", "/admin/api/resources/sales/deals/records?tab=open", nil)
	if out["total"].(float64) != 3 {
		t.Fatalf("tab won total %v", out["total"])
	}
	_, out = c.do("GET", "/admin/api/resources/sales/deals/records?q=support", nil)
	if out["total"].(float64) != 1 {
		t.Fatalf("search total %v", out["total"])
	}
	_, out = c.do("GET", "/admin/api/resources/sales/deals/records?filter.contactId=c1", nil)
	if out["total"].(float64) != 2 {
		t.Fatalf("filter total %v", out["total"])
	}
	row := out["records"].([]any)[0].(map[string]any)["data"].(map[string]any)
	if row["contactId__label"] != "Anna" {
		t.Fatalf("relation label %v", row)
	}
	_, p1 := c.do("GET", "/admin/api/resources/sales/deals/records?limit=2", nil)
	_, out = c.do("GET", "/admin/api/resources/sales/deals/records?limit=2&cursor="+p1["nextCursor"].(string), nil)
	if len(out["records"].([]any)) != 1 {
		t.Fatalf("cursor page 2: %v", out["records"])
	}
}

func TestCRUDValidationTrashRestoreAndExport(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	rec, out := c.do("POST", "/admin/api/resources/sales/deals/records", map[string]any{"data": map[string]any{"title": ""}})
	if rec.Code != 422 {
		t.Fatalf("missing required: %d %s", rec.Code, rec.Body)
	}
	rec, out = c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{"id": "c9", "data": map[string]any{"name": "Olga"}})
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	rec, out = c.do("PATCH", "/admin/api/resources/sales/contacts/records/c9", map[string]any{"version": 1, "data": map[string]any{"company": "Globex"}})
	if rec.Code != 200 || out["data"].(map[string]any)["company"] != "Globex" {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	rec, _ = c.do("PATCH", "/admin/api/resources/sales/contacts/records/c9", map[string]any{"version": 1, "data": map[string]any{"company": "Stale"}})
	if rec.Code != 409 {
		t.Fatalf("stale patch: %d", rec.Code)
	}
	if rec, _ := c.do("DELETE", "/admin/api/resources/sales/contacts/records/c9", nil); rec.Code != 200 {
		t.Fatalf("delete: %d", rec.Code)
	}
	_, out = c.do("GET", "/admin/api/resources/sales/contacts/records?trash=1", nil)
	if out["total"].(float64) != 1 {
		t.Fatalf("trash: %v", out)
	}
	if rec, _ := c.do("POST", "/admin/api/resources/sales/contacts/bulk", map[string]any{"action": "restore", "ids": []string{"c9"}}); rec.Code != 200 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/records/c9", nil); rec.Code != 200 {
		t.Fatalf("restored record missing: %d", rec.Code)
	}
	rec, _ = c.do("POST", "/admin/api/resources/sales/deals/bulk", map[string]any{"action": "update", "ids": []string{"d1", "d3"}, "data": map[string]any{"pipeline": "default", "title": "Bulk"}})
	if rec.Code != 200 {
		t.Fatalf("bulk update: %d %s", rec.Code, rec.Body)
	}
	_, out = c.do("GET", "/admin/api/resources/sales/deals/records?q=bulk", nil)
	if out["total"].(float64) != 2 {
		t.Fatalf("bulk update result %v", out["total"])
	}
	rec, _ = c.do("GET", "/admin/api/resources/sales/deals/export.csv", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "title") || !strings.Contains(rec.Header().Get("Content-Disposition"), "deals.csv") {
		t.Fatalf("export: %d %s", rec.Code, rec.Body)
	}
	_, out = c.do("GET", "/admin/api/resources/sales/contacts/records/c1", nil)
	if len(out["related"].([]any)) == 0 {
		t.Fatalf("related records missing: %v", out)
	}
}

func TestDashboardSearchPluginsAndUploads(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	for _, path := range []string{"/admin/api/dashboard", "/admin/api/search?q=anna", "/admin/api/activity",
		"/admin/api/plugins/queue", "/admin/api/plugins/health", "/admin/api/plugins/logs", "/admin/api/plugins/backups",
		"/admin/api/plugins/calendar?month=2026-12", "/admin/api/plugins/mcp", "/admin/api/plugins/impersonate", "/admin/api/roles"} {
		if rec, _ := c.do("GET", path, nil); rec.Code != 200 {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	_, out := c.do("GET", "/admin/api/search?q=anna", nil)
	if len(out["groups"].([]any)) == 0 {
		t.Fatalf("search found nothing: %v", out)
	}
	if rec, _ := c.do("POST", "/admin/api/plugins/backups", nil); rec.Code != 201 {
		t.Fatalf("backup: %d %s", rec.Code, rec.Body)
	}

	upload := func(name string, data []byte) int {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", name)
		fw.Write(data)
		mw.Close()
		req := httptest.NewRequest("POST", "/admin/api/uploads", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.AddCookie(c.cookie)
		req.Header.Set("X-CSRF-Token", c.csrf)
		rec := httptest.NewRecorder()
		c.h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := upload("a.png", []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 'I', 'H', 'D', 'R'}); code != 201 {
		t.Fatalf("png upload: %d", code)
	}
	if code := upload("a.png", []byte("<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>")); code != 415 {
		t.Fatalf("svg upload disguised as png: %d", code)
	}
}

func TestRolesLimitAccess(t *testing.T) {
	c, p := setup(t, true)
	_ = p
	if _, err := c.authEnv.users.CreateUser(context.Background(), "second@example.test", "second", "ops", "Pass!12345"); err != nil {
		t.Fatal(err)
	}
	c.login("admin", "admin@123")
	// Switch the session's role by assigning the viewer role to admin.
	if rec, _ := c.do("PUT", "/admin/api/users/admin", map[string]string{"name": "Admin", "role": "viewer"}); rec.Code != 200 {
		t.Fatalf("assign role: %d", rec.Code)
	}
	c.cookie = nil
	c.login("admin", "admin@123")
	if rec, _ := c.do("GET", "/admin/api/resources/sales/deals/records", nil); rec.Code != 200 {
		t.Fatalf("viewer read: %d", rec.Code)
	}
	if rec, _ := c.do("POST", "/admin/api/resources/sales/deals/records", map[string]any{"data": map[string]any{}}); rec.Code != 403 {
		t.Fatalf("viewer create: %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/plugins/backups", nil); rec.Code != 403 {
		t.Fatalf("viewer backups: %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/roles", nil); rec.Code != 403 {
		t.Fatalf("viewer roles: %d", rec.Code)
	}
}

func TestCursorPaginationAndPushedDownFilters(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")

	// Fast path: cursor pagination with limit=2 across 3 deals.
	rec, page1 := c.do("GET", "/admin/api/resources/sales/deals/records?limit=2", nil)
	if rec.Code != 200 {
		t.Fatalf("page1: %d %s", rec.Code, rec.Body)
	}
	rows1 := page1["records"].([]any)
	if len(rows1) != 2 || page1["hasMore"] != true {
		t.Fatalf("expected 2 rows and hasMore=true, got len=%d hasMore=%v", len(rows1), page1["hasMore"])
	}
	if page1["total"] != float64(3) {
		t.Fatalf("multi-page fast path total should count all filtered rows, got %v", page1["total"])
	}
	cur, _ := page1["nextCursor"].(string)
	if cur == "" {
		t.Fatal("expected non-empty nextCursor")
	}

	rec, page2 := c.do("GET", "/admin/api/resources/sales/deals/records?limit=2&cursor="+cur, nil)
	if rec.Code != 200 {
		t.Fatalf("page2: %d %s", rec.Code, rec.Body)
	}
	rows2 := page2["records"].([]any)
	if len(rows2) != 1 || page2["hasMore"] != false {
		t.Fatalf("expected 1 row and hasMore=false, got len=%d hasMore=%v", len(rows2), page2["hasMore"])
	}

	// Pushed-down exact equality filter on contactId=c1 (2 deals fit on one page -> cheap total).
	rec, filt := c.do("GET", "/admin/api/resources/sales/deals/records?filter.contactId=c1&limit=24", nil)
	if rec.Code != 200 {
		t.Fatalf("filter: %d %s", rec.Code, rec.Body)
	}
	if filt["total"].(float64) != 2 {
		t.Fatalf("expected 2 deals for c1, got %v", filt["total"])
	}

	// Sorted path also paginates with cursor.
	rec, sp1 := c.do("GET", "/admin/api/resources/sales/deals/records?sort=title&limit=2", nil)
	if rec.Code != 200 || sp1["hasMore"] != true {
		t.Fatalf("sorted page1: %d %v", rec.Code, sp1)
	}
	rec, sp2 := c.do("GET", "/admin/api/resources/sales/deals/records?sort=title&limit=2&cursor="+sp1["nextCursor"].(string), nil)
	if rec.Code != 200 || len(sp2["records"].([]any)) != 1 || sp2["hasMore"] != false {
		t.Fatalf("sorted page2: %d %v", rec.Code, sp2)
	}
}
