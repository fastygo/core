package panel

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
)

// Regression for the adminity CRM scenario: in a dataset split by team_id, collections without
// that column (contacts, audit_log) are shared. A tenant user sees every shared contact, audit
// writes by a tenant-bound principal succeed, and deals stay isolated.
func TestColumnTenancyKeepsSharedCollectionsVisible(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	model := json.RawMessage(`{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"sales","collections":[
	 {"name":"deals","fields":[{"name":"team_id","type":"string"},{"name":"title","type":"string","required":true}]},
	 {"name":"contacts","fields":[{"name":"name","type":"string","required":true}]},
	 {"name":"audit_log","fields":[{"name":"entityId","type":"string","required":true},{"name":"action","type":"string","required":true}]}]}`)
	admin := domain.OfflinePrincipal{}
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: model}); err != nil {
		t.Fatal(err)
	}
	for id, team := range map[string]string{"deal-alpha": "alpha", "deal-beta": "beta"} {
		if _, err := svc.CreateRecord(ctx, admin, "sales", "deals", id, map[string]any{"team_id": team, "title": id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"contact-1", "contact-2"} {
		if _, err := svc.CreateRecord(ctx, admin, "sales", "contacts", id, map[string]any{"name": id}); err != nil {
			t.Fatal(err)
		}
	}
	m := openMeta(t, ":memory:")
	p, h := newInternalTestPanel(t, svc, m, Config{Media: st, Dev: true, Tenancy: &Tenancy{Column: "team_id", TenantScoped: map[string]bool{"contacts": false}, Of: func(context.Context, meta.Session) []Tenant {
		return []Tenant{{ID: "alpha", Name: "Alpha"}, {ID: "beta", Name: "Beta"}}
	}}})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	_ = p
	var cookie *http.Cookie
	get := func(path string) (int, string) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	login := httptest.NewRequest(http.MethodPost, "/admin/api/auth/login", strings.NewReader(`{"username":"admin","password":"admin@123"}`))
	login.Header.Set("Content-Type", "application/json")
	lw := httptest.NewRecorder()
	h.ServeHTTP(lw, login)
	if lw.Code != 200 {
		t.Fatalf("login: %d %s", lw.Code, lw.Body)
	}
	for _, ck := range lw.Result().Cookies() {
		cookie = ck
	}

	code, body := get("/admin/api/resources/sales/contacts/records")
	if code != 200 || !strings.Contains(body, "contact-1") || !strings.Contains(body, "contact-2") {
		t.Fatalf("tenant user must see shared contacts: %d %s", code, body)
	}
	code, body = get("/admin/api/resources/sales/deals/records")
	if code != 200 || !strings.Contains(body, "deal-alpha") || strings.Contains(body, "deal-beta") {
		t.Fatalf("deals must stay tenant-isolated: %d %s", code, body)
	}
	if code, _ := get("/admin/api/resources/sales/deals/records/deal-beta"); code != 404 {
		t.Fatalf("foreign deal: %d, want 404", code)
	}

	// A tenant-bound principal writes the shared audit_log, as CRM stage transitions do.
	tctx := context.WithValue(ctx, tenantKey{}, &tenantScope{column: "team_id", current: Tenant{ID: "alpha"}})
	pr := p.Principal(tctx, meta.Session{UserID: "admin", Username: "admin", Role: "admin"})
	if domain.PrincipalTenant(pr) != "alpha" {
		t.Fatalf("principal tenant = %q, want alpha", domain.PrincipalTenant(pr))
	}
	if _, err := svc.CreateRecord(tctx, pr, "sales", "audit_log", "", map[string]any{"entityId": "deal-alpha", "action": "stage.transition"}); err != nil {
		t.Fatalf("audit_log write by tenant principal: %v", err)
	}
	if _, err := svc.GetRecord(tctx, pr, "sales", "deals", "deal-beta"); err == nil {
		t.Fatal("tenant principal read a foreign deal")
	}
}
