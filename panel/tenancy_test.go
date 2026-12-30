package panel_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"
	"github.com/fastygo/server/pkg/store/factory"

	"github.com/fastygo/core/auth"
	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

type multiUserAuth struct{}

func (multiUserAuth) Name() string { return "test" }
func (multiUserAuth) Authenticate(_ context.Context, u, pw string) (auth.Identity, error) {
	if pw == u+"@123" {
		return auth.Identity{ID: u, Username: u, Name: u, Role: u}, nil
	}
	return auth.Identity{}, auth.ErrInvalidCredentials
}

func uploadPNG(t *testing.T, c *client, filename string, payload []byte) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(payload)
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/api/uploads", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestTenancyDatasetIsolation(t *testing.T) {
	ctx := context.Background()
	st, err := factory.Open(ctx, "sqlite://"+t.TempDir()+"/core.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	for _, ds := range []string{"acme", "beta"} {
		if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: ds, Name: ds, EntityModel: salesModel(t)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.CreateRecord(ctx, admin, "acme", "contacts", "ac1", map[string]any{"name": "Acme Alice", "company": "AcmeCorp", "email": "alice@acme.test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "acme", "deals", "ad1", map[string]any{"title": "Acme Deal", "pipeline": "default", "stage": "new", "status": "open", "contactId": "ac1", "amount": float64(500), "lastActivityAt": "2026-12-10T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "beta", "contacts", "bc1", map[string]any{"name": "Beta Bob", "company": "BetaCorp", "email": "bob@beta.test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "beta", "deals", "bd1", map[string]any{"title": "Beta Deal", "pipeline": "default", "stage": "new", "status": "open", "contactId": "bc1", "amount": float64(900), "lastActivityAt": "2026-12-12T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}

	m, err := meta.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })

	var pluginSeenTenant string
	p := panel.New(svc, m, panel.Config{
		Dev:      true,
		Auth:     auth.Chain{Passwords: []auth.PasswordProvider{multiUserAuth{}}},
		Datasets: []string{"acme", "beta"},
		Tenancy: &panel.Tenancy{
			Label: "Company",
			Of: func(_ context.Context, s meta.Session) []panel.Tenant {
				if s.Username == "viewer" {
					return nil
				}
				if s.Username == "editor" {
					return []panel.Tenant{{ID: "acme", Name: "Acme", Datasets: []string{"acme"}}}
				}
				return []panel.Tenant{
					{ID: "acme", Name: "Acme", Datasets: []string{"acme"}},
					{ID: "beta", Name: "Beta", Datasets: []string{"beta"}},
				}
			},
		},
	})
	p.RegisterPlugin(panel.ExternalPlugin{
		Name:  "tenant-echo",
		Label: "Echo",
		Icon:  "box",
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tnt, ok := panel.CurrentTenant(r.Context())
			if !ok {
				http.Error(w, "missing", http.StatusInternalServerError)
				return
			}
			pluginSeenTenant = tnt.ID
			_ = json.NewEncoder(w).Encode(map[string]string{"tenant": tnt.ID})
		}),
	})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}

	noTenant := &client{t: t, h: p.Handler()}
	noTenant.login("viewer", "viewer@123")
	if rec, _ := noTenant.do("GET", "/admin/api/meta", nil); rec.Code != 403 {
		t.Fatalf("expected 403 for user with no tenants, got %d %s", rec.Code, rec.Body)
	}

	ed := &client{t: t, h: p.Handler()}
	ed.login("editor", "editor@123")
	if rec, _ := ed.do("POST", "/admin/api/tenant", map[string]string{"id": "beta"}); rec.Code != 403 {
		t.Fatalf("expected 403 switching to unauthorized tenant, got %d", rec.Code)
	}
	req := httptest.NewRequest("GET", "/admin/api/meta", nil)
	req.AddCookie(ed.cookie)
	req = panel.InTenant(req, "beta")
	rr := httptest.NewRecorder()
	p.Handler().ServeHTTP(rr, req)
	if rr.Code != 403 {
		t.Fatalf("expected 403 for InTenant unauthorized, got %d", rr.Code)
	}

	c := &client{t: t, h: p.Handler()}
	c.login("admin", "admin@123")

	rec, metaResp := c.do("GET", "/admin/api/meta", nil)
	if rec.Code != 200 {
		t.Fatalf("meta: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "\"acme\"") || strings.Contains(rec.Body.String(), "\"dataset\":\"beta\"") {
		t.Fatalf("meta leaked beta dataset: %s", rec.Body)
	}
	if metaResp["tenancy"] == nil {
		t.Fatalf("meta missing tenancy payload")
	}

	if rec, _ := c.do("GET", "/admin/api/dashboard", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "beta") {
		t.Fatalf("dashboard leaked beta: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("GET", "/admin/api/search?q=Beta", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "Beta") {
		t.Fatalf("search leaked beta: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/beta/contacts/records", nil); rec.Code != 404 {
		t.Fatalf("cross-tenant list expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/beta/contacts/records/bc1", nil); rec.Code != 404 {
		t.Fatalf("cross-tenant direct GET expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("POST", "/admin/api/resources/beta/contacts/records", map[string]any{"data": map[string]any{"name": "Hack"}}); rec.Code != 404 {
		t.Fatalf("cross-tenant POST expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("PATCH", "/admin/api/resources/beta/contacts/records/bc1", map[string]any{"version": 1, "data": map[string]any{"name": "Hack"}}); rec.Code != 404 {
		t.Fatalf("cross-tenant PATCH expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("DELETE", "/admin/api/resources/beta/contacts/records/bc1", nil); rec.Code != 404 {
		t.Fatalf("cross-tenant DELETE expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/beta/contacts/options", nil); rec.Code != 404 {
		t.Fatalf("cross-tenant picker options expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("POST", "/admin/api/resources/beta/contacts/bulk", map[string]any{"action": "delete", "ids": []string{"bc1"}}); rec.Code != 404 {
		t.Fatalf("cross-tenant bulk expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/beta/contacts/export.csv", nil); rec.Code != 404 {
		t.Fatalf("cross-tenant export expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/plugins/calendar?month=2026-12", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "Beta Deal") {
		t.Fatalf("calendar leaked beta: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("POST", "/admin/api/plugins/queue/beta/job-1/retry", nil); rec.Code != 404 {
		t.Fatalf("cross-tenant queue retry expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/plugins/mcp", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "beta/") {
		t.Fatalf("mcp info leaked beta: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("POST", "/admin/api/plugins/mcp/call", map[string]any{"tool": "list_resources"}); rec.Code != 200 || strings.Contains(rec.Body.String(), "\"beta\"") {
		t.Fatalf("mcp list_resources leaked beta: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("POST", "/admin/api/plugins/mcp/call", map[string]any{"tool": "query_records", "args": map[string]any{"dataset": "beta", "collection": "contacts"}}); rec.Code != 404 {
		t.Fatalf("mcp query_records cross-tenant expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/plugins/ext/tenant-echo", nil); rec.Code != 200 || pluginSeenTenant != "acme" {
		t.Fatalf("plugin CurrentTenant: code=%d tenant=%q", rec.Code, pluginSeenTenant)
	}

	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	uRec, uBody := uploadPNG(t, c, "acme.png", png)
	if uRec.Code != 201 {
		t.Fatalf("acme upload: %d %s", uRec.Code, uRec.Body)
	}
	digest := uBody["digest"].(string)

	vRec, vBody := c.do("POST", "/admin/api/views", map[string]any{"resource": "acme/contacts", "name": "Acme View", "query": "q=Alice"})
	if vRec.Code != 201 {
		t.Fatalf("acme view: %d %s", vRec.Code, vRec.Body)
	}
	viewID := vBody["id"].(string)
	if rec, _ := c.do("POST", "/admin/api/views", map[string]any{"resource": "beta/contacts", "name": "Bad View"}); rec.Code != 404 {
		t.Fatalf("cross-tenant view create expected 404, got %d", rec.Code)
	}

	_ = p.Notify(panel.WithTenantID(ctx, "acme"), "admin", "Acme Alert", "Only for acme", "")
	_ = p.Notify(panel.WithTenantID(ctx, "beta"), "admin", "Beta Alert", "Only for beta", "")
	_ = p.WriteLog(panel.WithTenantID(ctx, "acme"), "info", "acme log line", nil)
	_ = p.WriteLog(panel.WithTenantID(ctx, "beta"), "info", "beta log line", nil)

	bkRec, bkBody := c.do("POST", "/admin/api/plugins/backups", nil)
	if bkRec.Code != 201 {
		t.Fatalf("acme backup: %d %s", bkRec.Code, bkRec.Body)
	}
	acmeBackup := bkBody["name"].(string)
	dlRec, _ := c.do("GET", "/admin/api/plugins/backups/"+acmeBackup, nil)
	if dlRec.Code != 200 || !strings.Contains(dlRec.Body.String(), "\"acme\"") || strings.Contains(dlRec.Body.String(), "\"beta\"") {
		t.Fatalf("acme backup leaked beta: %d %s", dlRec.Code, dlRec.Body)
	}

	nRec, nBody := c.do("GET", "/admin/api/notifications", nil)
	if nRec.Code != 200 || nBody["unread"].(float64) != 1 || strings.Contains(nRec.Body.String(), "Beta Alert") {
		t.Fatalf("acme notifications leaked beta: %d %s", nRec.Code, nRec.Body)
	}
	acmeNotifID := int64(nBody["notifications"].([]any)[0].(map[string]any)["id"].(float64))

	if rec, _ := c.do("POST", "/admin/api/tenant", map[string]string{"id": "beta"}); rec.Code != 200 {
		t.Fatalf("switch to beta: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("GET", "/admin/api/plugins/ext/tenant-echo", nil); rec.Code != 200 || pluginSeenTenant != "beta" {
		t.Fatalf("plugin CurrentTenant after switch: code=%d tenant=%q", rec.Code, pluginSeenTenant)
	}

	if rec, _ := c.do("GET", "/admin/api/uploads", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), digest) {
		t.Fatalf("beta uploads leaked acme: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("GET", "/admin/api/uploads/"+digest, nil); rec.Code != 404 {
		t.Fatalf("beta upload GET cross-tenant expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("DELETE", "/admin/api/uploads/"+digest, nil); rec.Code != 404 {
		t.Fatalf("beta upload DELETE cross-tenant expected 404, got %d", rec.Code)
	}
	if rec, _ := uploadPNG(t, c, "beta.png", png); rec.Code != 201 {
		t.Fatalf("beta same-digest upload: %d", rec.Code)
	}
	if rec, _ := c.do("DELETE", "/admin/api/uploads/"+digest, nil); rec.Code != 200 {
		t.Fatalf("beta delete own upload: %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/views?resource=acme/contacts", nil); rec.Code != 404 {
		t.Fatalf("beta views leaked acme: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("DELETE", "/admin/api/views/"+viewID, nil); rec.Code != 404 {
		t.Fatalf("beta delete acme view expected 404, got %d", rec.Code)
	}
	if rec, body := c.do("GET", "/admin/api/notifications", nil); rec.Code != 200 || body["unread"].(float64) != 1 || strings.Contains(rec.Body.String(), "Acme Alert") {
		t.Fatalf("beta notifications leaked acme: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("POST", fmt.Sprintf("/admin/api/notifications/%d/read", acmeNotifID), nil); rec.Code != 404 {
		t.Fatalf("beta mark acme notification read expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("POST", "/admin/api/notifications/read-all", nil); rec.Code != 200 {
		t.Fatalf("beta read-all: %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/plugins/logs", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "acme log line") || !strings.Contains(rec.Body.String(), "beta log line") {
		t.Fatalf("beta logs leaked acme: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("GET", "/admin/api/plugins/backups", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), acmeBackup) {
		t.Fatalf("beta backups leaked acme: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("GET", "/admin/api/plugins/backups/"+acmeBackup, nil); rec.Code != 404 {
		t.Fatalf("beta download acme backup expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("DELETE", "/admin/api/plugins/backups/"+acmeBackup, nil); rec.Code != 404 {
		t.Fatalf("beta delete acme backup expected 404, got %d", rec.Code)
	}

	if rec, _ := c.do("POST", "/admin/api/tenant", map[string]string{"id": "acme"}); rec.Code != 200 {
		t.Fatalf("switch back to acme: %d", rec.Code)
	}
	if rec, body := c.do("GET", "/admin/api/notifications", nil); rec.Code != 200 || body["unread"].(float64) != 1 {
		t.Fatalf("acme notification affected by beta read-all: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("GET", "/admin/api/uploads/"+digest, nil); rec.Code != 200 {
		t.Fatalf("acme upload missing after beta deleted same digest: %d", rec.Code)
	}

	pinReq := httptest.NewRequest("GET", "/admin/api/resources/beta/contacts/records", nil)
	pinReq.AddCookie(c.cookie)
	pinReq = panel.InTenant(pinReq, "beta")
	pinRec := httptest.NewRecorder()
	p.Handler().ServeHTTP(pinRec, pinReq)
	if pinRec.Code != 200 || !strings.Contains(pinRec.Body.String(), "Beta Bob") {
		t.Fatalf("InTenant beta read failed: %d %s", pinRec.Code, pinRec.Body)
	}
}

func TestTenancyColumnIsolation(t *testing.T) {
	ctx := context.Background()
	st, err := factory.Open(ctx, "sqlite://"+t.TempDir()+"/core.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc := service.NewCoreService(st, st, st, st, st)

	model := json.RawMessage("{\"$schema\":\"urn:smarty-cab:entity:3\",\"version\":3,\"name\":\"shared\",\"collections\":[{\"name\":\"tickets\",\"fields\":[{\"name\":\"team_id\",\"type\":\"string\",\"required\":true},{\"name\":\"title\",\"type\":\"string\",\"required\":true},{\"name\":\"dueAt\",\"type\":\"date\"}]}]}")
	admin := domain.OfflinePrincipal{}
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "shared", Name: "shared", EntityModel: model}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "shared", "tickets", "t-alpha", map[string]any{"team_id": "alpha", "title": "Alpha Ticket", "dueAt": "2026-12-10"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "shared", "tickets", "t-beta", map[string]any{"team_id": "beta", "title": "Beta Ticket", "dueAt": "2026-12-11"}); err != nil {
		t.Fatal(err)
	}

	m, err := meta.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })

	p := panel.New(svc, m, panel.Config{
		Dev: true,
		Tenancy: &panel.Tenancy{
			Column: "team_id",
			Of: func(_ context.Context, _ meta.Session) []panel.Tenant {
				return []panel.Tenant{
					{ID: "alpha", Name: "Alpha"},
					{ID: "beta", Name: "Beta"},
				}
			},
		},
	})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}

	c := &client{t: t, h: p.Handler()}
	c.login("admin", "admin@123")

	if rec, _ := c.do("GET", "/admin/api/meta", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "\"name\":\"team_id\"") {
		t.Fatalf("meta exposed tenant column: %d %s", rec.Code, rec.Body)
	}

	for _, path := range []string{
		"/admin/api/resources/shared/tickets/records",
		"/admin/api/resources/shared/tickets/options",
		"/admin/api/search?q=Ticket",
		"/admin/api/dashboard",
		"/admin/api/plugins/calendar?month=2026-12",
		"/admin/api/resources/shared/tickets/export.csv",
	} {
		rec, _ := c.do("GET", path, nil)
		if rec.Code != 200 || strings.Contains(rec.Body.String(), "Beta Ticket") {
			t.Fatalf("%s leaked beta record: %d %s", path, rec.Code, rec.Body)
		}
	}
	if rec, _ := c.do("POST", "/admin/api/plugins/mcp/call", map[string]any{"tool": "query_records", "args": map[string]any{"dataset": "shared", "collection": "tickets"}}); rec.Code != 200 || strings.Contains(rec.Body.String(), "Beta Ticket") {
		t.Fatalf("mcp query_records leaked beta: %d %s", rec.Code, rec.Body)
	}

	if rec, _ := c.do("GET", "/admin/api/resources/shared/tickets/records/t-beta", nil); rec.Code != 404 {
		t.Fatalf("direct GET cross-tenant expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("PATCH", "/admin/api/resources/shared/tickets/records/t-beta", map[string]any{"version": 1, "data": map[string]any{"title": "Stolen"}}); rec.Code != 404 {
		t.Fatalf("direct PATCH cross-tenant expected 404, got %d", rec.Code)
	}
	if rec, _ := c.do("DELETE", "/admin/api/resources/shared/tickets/records/t-beta", nil); rec.Code != 404 {
		t.Fatalf("direct DELETE cross-tenant expected 404, got %d", rec.Code)
	}
	if rec, body := c.do("POST", "/admin/api/resources/shared/tickets/bulk", map[string]any{"action": "delete", "ids": []string{"t-beta"}}); rec.Code != 200 || body["done"].(float64) != 0 {
		t.Fatalf("bulk delete touched cross-tenant record: %d %s", rec.Code, rec.Body)
	}

	cRec, cBody := c.do("POST", "/admin/api/resources/shared/tickets/records", map[string]any{"data": map[string]any{"title": "Created In Alpha", "team_id": "beta"}})
	if cRec.Code != 201 {
		t.Fatalf("create in alpha: %d %s", cRec.Code, cRec.Body)
	}
	createdID := cBody["id"].(string)
	if rec, _ := c.do("PATCH", "/admin/api/resources/shared/tickets/records/"+createdID, map[string]any{"version": 1, "data": map[string]any{"title": "Still Alpha", "team_id": "beta"}}); rec.Code != 200 {
		t.Fatalf("patch in alpha: %d %s", rec.Code, rec.Body)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "tickets.csv")
	_, _ = fw.Write([]byte("title,team_id\nImported Alpha,beta\n"))
	_ = mw.Close()
	impReq := httptest.NewRequest("POST", "/admin/api/resources/shared/tickets/import.csv", &buf)
	impReq.Header.Set("Content-Type", mw.FormDataContentType())
	impReq.AddCookie(c.cookie)
	impReq.Header.Set("X-CSRF-Token", c.csrf)
	impRec := httptest.NewRecorder()
	p.Handler().ServeHTTP(impRec, impReq)
	if impRec.Code != 200 {
		t.Fatalf("import in alpha: %d %s", impRec.Code, impRec.Body)
	}

	if rec, _ := c.do("DELETE", "/admin/api/resources/shared/tickets/records/t-alpha", nil); rec.Code != 200 {
		t.Fatalf("soft delete t-alpha: %d", rec.Code)
	}

	bkRec, bkBody := c.do("POST", "/admin/api/plugins/backups", nil)
	if bkRec.Code != 201 {
		t.Fatalf("alpha backup: %d %s", bkRec.Code, bkRec.Body)
	}
	if rec, _ := c.do("GET", "/admin/api/plugins/backups/"+bkBody["name"].(string), nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "Beta Ticket") {
		t.Fatalf("alpha backup leaked beta row: %d %s", rec.Code, rec.Body)
	}

	if rec, _ := c.do("POST", "/admin/api/tenant", map[string]string{"id": "beta"}); rec.Code != 200 {
		t.Fatalf("switch to beta: %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/shared/tickets/records", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "Alpha") || !strings.Contains(rec.Body.String(), "Beta Ticket") {
		t.Fatalf("beta list leaked alpha: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/shared/tickets/records?trash=1", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "t-alpha") {
		t.Fatalf("beta trash leaked alpha: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("DELETE", "/admin/api/resources/shared/tickets/records/t-alpha?force=1", nil); rec.Code != 404 {
		t.Fatalf("beta force-delete alpha trash expected 404, got %d", rec.Code)
	}
}

func TestAuthzFixes(t *testing.T) {
	c, p := setup(t, true)
	c.login("admin", "admin@123")

	if rec, _ := c.do("PATCH", "/admin/api/resources/sales/contacts/records/c1", map[string]any{
		"version": 1,
		"data":    map[string]any{"email": "secret-anna@example.com", "phone": "+1-555-9999"},
	}); rec.Code != 200 {
		t.Fatalf("seed contact pii: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("PATCH", "/admin/api/resources/sales/deals/records/d1", map[string]any{
		"version": 1,
		"data":    map[string]any{"title": "Website v2"},
	}); rec.Code != 200 {
		t.Fatalf("seed deal activity: %d %s", rec.Code, rec.Body)
	}
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	uRec, uBody := uploadPNG(t, c, "secret.png", png)
	if uRec.Code != 201 {
		t.Fatalf("admin upload: %d", uRec.Code)
	}
	digest := uBody["digest"].(string)

	// (a) Real scoped principal & PII masking on list, direct GET, export, and MCP.
	if rec, _ := c.do("PUT", "/admin/api/roles/viewer", map[string]any{
		"label": "Viewer",
		"grants": map[string][]string{
			"*":          {"read", "export"},
			"plugin:mcp": {"read"},
		},
	}); rec.Code != 200 {
		t.Fatalf("update viewer role: %d", rec.Code)
	}
	v := &client{t: t, h: p.Handler()}
	v.login("admin", "admin@123")
	if rec, _ := v.do("POST", "/admin/api/plugins/impersonate", map[string]string{"username": "viewer"}); rec.Code != 200 {
		t.Fatalf("impersonate viewer: %d %s", rec.Code, rec.Body)
	}
	for _, path := range []string{
		"/admin/api/resources/sales/contacts/records",
		"/admin/api/resources/sales/contacts/records/c1",
		"/admin/api/resources/sales/contacts/export.csv",
	} {
		rec, _ := v.do("GET", path, nil)
		if rec.Code != 200 {
			t.Fatalf("viewer %s: %d %s", path, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "secret-anna@example.com") || strings.Contains(rec.Body.String(), "+1-555-9999") {
			t.Fatalf("viewer %s leaked PII: %s", path, rec.Body)
		}
	}
	mcpRec, _ := v.do("POST", "/admin/api/plugins/mcp/call", map[string]any{
		"tool": "query_records",
		"args": map[string]any{"dataset": "sales", "collection": "contacts"},
	})
	if mcpRec.Code != 200 || strings.Contains(mcpRec.Body.String(), "secret-anna@example.com") {
		t.Fatalf("viewer MCP leaked PII: %d %s", mcpRec.Code, mcpRec.Body)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/records/c1", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "secret-anna@example.com") {
		t.Fatalf("admin should see PII: %d %s", rec.Code, rec.Body)
	}

	// (b) Deals-only role cannot see contactId__label, contacts activity, or media.
	if rec, _ := c.do("PUT", "/admin/api/roles/deals_only", map[string]any{
		"label":  "Deals Only",
		"grants": map[string][]string{"sales/deals": {"read", "create", "update", "delete"}},
	}); rec.Code != 200 {
		t.Fatalf("create deals_only role: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("PUT", "/admin/api/users/editor", map[string]string{"name": "Editor", "role": "deals_only"}); rec.Code != 200 {
		t.Fatalf("assign deals_only: %d", rec.Code)
	}
	dOnly := &client{t: t, h: p.Handler()}
	dOnly.login("admin", "admin@123")
	if rec, _ := dOnly.do("POST", "/admin/api/plugins/impersonate", map[string]string{"username": "editor"}); rec.Code != 200 {
		t.Fatalf("impersonate editor: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := dOnly.do("GET", "/admin/api/resources/sales/deals/records", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "contactId__label") || strings.Contains(rec.Body.String(), "Anna") {
		t.Fatalf("deals-only role leaked contact label: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := dOnly.do("GET", "/admin/api/activity", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "\"contacts\"") || !strings.Contains(rec.Body.String(), "\"deals\"") {
		t.Fatalf("deals-only /api/activity leaked contacts: %d %s", rec.Code, rec.Body)
	}
	if rec, dashBody := dOnly.do("GET", "/admin/api/dashboard", nil); rec.Code != 200 {
		t.Fatalf("deals-only /api/dashboard: %d %s", rec.Code, rec.Body)
	} else {
		actJSON, _ := json.Marshal(dashBody["activity"])
		if strings.Contains(string(actJSON), "\"contacts\"") || !strings.Contains(string(actJSON), "\"deals\"") {
			t.Fatalf("deals-only /api/dashboard leaked contacts activity: %s", actJSON)
		}
	}
	if rec, _ := dOnly.do("GET", "/admin/api/uploads", nil); rec.Code != 403 {
		t.Fatalf("deals-only list media expected 403, got %d", rec.Code)
	}
	if rec, _ := dOnly.do("GET", "/admin/api/uploads/"+digest, nil); rec.Code != 403 {
		t.Fatalf("deals-only get media expected 403, got %d", rec.Code)
	}
	if rec, _ := uploadPNG(t, dOnly, "nope.png", png); rec.Code != 403 {
		t.Fatalf("deals-only upload media expected 403, got %d", rec.Code)
	}
	if rec, _ := dOnly.do("DELETE", "/admin/api/uploads/"+digest, nil); rec.Code != 403 {
		t.Fatalf("deals-only delete media expected 403, got %d", rec.Code)
	}

	// (c) Live role refresh on existing session + profile save never writes old role back.
	if rec, _ := dOnly.do("PATCH", "/admin/api/resources/sales/deals/records/d1", map[string]any{"version": 2, "data": map[string]any{"title": "Website v3"}}); rec.Code != 200 {
		t.Fatalf("deals_only update before demotion: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("PUT", "/admin/api/users/editor", map[string]string{"name": "Editor", "role": "viewer"}); rec.Code != 200 {
		t.Fatalf("demote editor to viewer: %d", rec.Code)
	}
	if rec, _ := dOnly.do("PATCH", "/admin/api/resources/sales/deals/records/d1", map[string]any{"version": 3, "data": map[string]any{"title": "Should Fail"}}); rec.Code != 403 {
		t.Fatalf("existing session should be demoted immediately, got %d", rec.Code)
	}
	if rec, _ := dOnly.do("PATCH", "/admin/api/profile", map[string]string{"displayName": "Ed New", "locale": "en", "timezone": "UTC"}); rec.Code != 200 {
		t.Fatalf("profile patch: %d %s", rec.Code, rec.Body)
	}
	if rec, body := dOnly.do("GET", "/admin/api/auth/me", nil); rec.Code != 200 || body["user"].(map[string]any)["role"] != "viewer" {
		t.Fatalf("profile patch corrupted role: %d %s", rec.Code, rec.Body)
	}

	// (d) Login rate limit keys on IP only (ignoring ephemeral port).
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest("POST", "/admin/api/auth/login", strings.NewReader("{\"username\":\"admin\",\"password\":\"wrong\"}"))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = fmt.Sprintf("198.51.100.7:%d", 10000+i)
		rr := httptest.NewRecorder()
		p.Handler().ServeHTTP(rr, req)
		if rr.Code != 401 {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, rr.Code)
		}
	}
	req11 := httptest.NewRequest("POST", "/admin/api/auth/login", strings.NewReader("{\"username\":\"admin\",\"password\":\"wrong\"}"))
	req11.Header.Set("Content-Type", "application/json")
	req11.RemoteAddr = "198.51.100.7:19999"
	rr11 := httptest.NewRecorder()
	p.Handler().ServeHTTP(rr11, req11)
	if rr11.Code != 429 {
		t.Fatalf("expected 429 on 11th attempt from same IP with different port, got %d", rr11.Code)
	}
	reqOther := httptest.NewRequest("POST", "/admin/api/auth/login", strings.NewReader("{\"username\":\"admin\",\"password\":\"wrong\"}"))
	reqOther.Header.Set("Content-Type", "application/json")
	reqOther.RemoteAddr = "198.51.100.8:10001"
	rrOther := httptest.NewRecorder()
	p.Handler().ServeHTTP(rrOther, reqOther)
	if rrOther.Code != 401 {
		t.Fatalf("different IP should get 401, got %d", rrOther.Code)
	}
}
