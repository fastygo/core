package panel_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

// Regression for column tenancy: collections that hold tenant data but lack the tenant column
// (audit_log, activities, tasks, intake) must not be readable across tenants on any read path.
// Reference contacts stay shared. History, the activity feed, notifications and media stay isolated.
func TestColumnTenancySharedCollectionReadsIsolated(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	model := json.RawMessage(`{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"sales","collections":[
	 {"name":"deals","fields":[{"name":"team_id","type":"string"},{"name":"title","type":"string","required":true}]},
	 {"name":"contacts","fields":[{"name":"name","type":"string","required":true}]},
	 {"name":"audit_log","fields":[{"name":"entityId","type":"string","required":true},{"name":"action","type":"string","required":true},{"name":"details","type":"string"}]},
	 {"name":"activities","fields":[{"name":"dealId","type":"string","required":true},{"name":"body","type":"string"}]},
	 {"name":"tasks","fields":[{"name":"dealId","type":"string","required":true},{"name":"title","type":"string"}]},
	 {"name":"intake","fields":[{"name":"email","type":"string"},{"name":"promotedDealId","type":"string"}]}]}`)
	admin := domain.OfflinePrincipal{}
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: model}); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for id, team := range map[string]string{"deal-alpha": "alpha", "deal-beta": "beta"} {
		_, err := svc.CreateRecord(ctx, admin, "sales", "deals", id, map[string]any{"team_id": team, "title": id})
		must(err)
	}
	_, err := svc.CreateRecord(ctx, admin, "sales", "contacts", "contact-1", map[string]any{"name": "Shared Contact"})
	must(err)
	for _, team := range []string{"alpha", "beta"} {
		_, err := svc.CreateRecord(ctx, admin, "sales", "audit_log", "audit-"+team, map[string]any{"entityId": "deal-" + team, "action": "stage.transition", "details": strings.ToUpper(team) + "-AUDIT"})
		must(err)
		_, err = svc.CreateRecord(ctx, admin, "sales", "activities", "act-"+team, map[string]any{"dealId": "deal-" + team, "body": strings.ToUpper(team) + "-ACT"})
		must(err)
		_, err = svc.CreateRecord(ctx, admin, "sales", "tasks", "task-"+team, map[string]any{"dealId": "deal-" + team, "title": strings.ToUpper(team) + "-TASK"})
		must(err)
		_, err = svc.CreateRecord(ctx, admin, "sales", "intake", "in-"+team, map[string]any{"email": strings.ToUpper(team) + "-INTAKE", "promotedDealId": "deal-" + team})
		must(err)
	}
	m := openMeta(t, ":memory:")
	tenancy := func() *panel.Tenancy {
		return &panel.Tenancy{Column: "team_id", TenantScoped: map[string]bool{"contacts": false}, Of: func(context.Context, meta.Session) []panel.Tenant {
			return []panel.Tenant{{ID: "alpha", Name: "Alpha"}, {ID: "beta", Name: "Beta"}}
		}}
	}
	p := panel.New(svc, m, panel.Config{Media: st, Dev: true, Tenancy: tenancy()})
	must(p.SeedRoles(ctx))
	c := &client{t: t, h: p.Handler()}
	c.login("admin", "admin@123")
	ph := panel.New(svc, m, panel.Config{Media: st, Dev: true, HTMLRuntime: true, Tenancy: tenancy()})
	ch := &client{t: t, h: ph.Handler(), cookie: c.cookie, csrf: c.csrf}

	body := func(cc *client, path string) (int, string) {
		rec, _ := cc.do("GET", path, nil)
		return rec.Code, rec.Body.String()
	}
	for _, who := range []struct{ tenant, foreign string }{{"alpha", "beta"}, {"beta", "alpha"}} {
		if rec, _ := c.do("POST", "/admin/api/tenant", map[string]string{"id": who.tenant}); rec.Code != 200 {
			t.Fatalf("switch to %s: %d", who.tenant, rec.Code)
		}
		f := strings.ToUpper(who.foreign)
		own := strings.ToUpper(who.tenant)
		type probe struct {
			path string
			cc   *client
		}
		for _, col := range []string{"audit_log", "activities", "tasks", "intake"} {
			for _, pr := range []probe{
				{"/admin/api/resources/sales/" + col + "/records", c},
				{"/admin/api/resources/sales/" + col + "/export.json", c},
				{"/admin/api/resources/sales/" + col + "/export.csv", c},
				{"/admin/r/sales/" + col, ch},
			} {
				code, b := body(pr.cc, pr.path)
				if strings.Contains(b, f+"-") || strings.Contains(b, "deal-"+who.foreign) {
					t.Errorf("%s: %s leaks %s data: %d %s", who.tenant, pr.path, who.foreign, code, b)
				}
				if col == "audit_log" && !strings.Contains(b, own+"-AUDIT") && !strings.Contains(b, "deal-"+who.tenant) {
					t.Errorf("%s: %s hides own audit rows: %d %s", who.tenant, pr.path, code, b)
				}
			}
			if code, b := body(c, "/admin/api/search?q="+f+"-"); strings.Contains(b, f+"-") {
				t.Errorf("%s: search leaks %s: %d %s", who.tenant, f, code, b)
			}
			rec, _ := mcpPost(t, p.MCPHandler(), c, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"records.list","arguments":{"datasetId":"sales","collection":"`+col+`"}}}`, true)
			if strings.Contains(rec.Body.String(), f+"-") || strings.Contains(rec.Body.String(), "deal-"+who.foreign) {
				t.Errorf("%s: MCP %s leaks %s: %s", who.tenant, col, who.foreign, rec.Body.String())
			}
		}
		if code, b := body(c, "/admin/api/resources/sales/audit_log/records/audit-"+who.foreign); code != 404 {
			t.Errorf("%s: direct GET foreign audit row: %d %s", who.tenant, code, b)
		}
		if _, b := body(c, "/admin/api/resources/sales/contacts/records"); !strings.Contains(b, "Shared Contact") {
			t.Errorf("%s: shared contacts hidden: %s", who.tenant, b)
		}
		if _, b := body(c, "/admin/api/dashboard"); strings.Contains(b, "deal-"+who.foreign) {
			t.Errorf("%s: dashboard leaks %s", who.tenant, who.foreign)
		}
	}

	c.do("POST", "/admin/api/tenant", map[string]string{"id": "alpha"})
	upload := func(name string, data []byte) string {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", name)
		_, _ = fw.Write(data)
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/admin/api/uploads", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.AddCookie(c.cookie)
		req.Header.Set("X-CSRF-Token", c.csrf)
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, req)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		d, _ := out["digest"].(string)
		if d == "" {
			t.Fatalf("upload %s: %d %s", name, w.Code, w.Body.String())
		}
		return d
	}
	upload("a.png", pngBytes)
	c.do("POST", "/admin/api/tenant", map[string]string{"id": "beta"})
	db := upload("b.png", append(append([]byte{}, pngBytes...), 7, 7))
	c.do("POST", "/admin/api/tenant", map[string]string{"id": "alpha"})
	if _, b := body(c, "/admin/api/uploads"); strings.Contains(b, db) {
		t.Errorf("alpha media library lists beta upload")
	}
	if code, _ := body(c, "/admin/api/uploads/"+db); code != 404 {
		t.Errorf("alpha fetched beta blob: %d", code)
	}
	if _, b := body(c, "/admin/api/resources/sales/deals/records/deal-beta/history"); strings.Contains(b, `"action"`) {
		t.Errorf("alpha read beta deal history: %s", b)
	}
	for _, path := range []string{"/admin/api/activity", "/admin/api/notifications", "/admin/api/plugins/backups"} {
		if _, b := body(c, path); strings.Contains(b, "BETA") || strings.Contains(b, "deal-beta") {
			t.Errorf("alpha %s leaks beta: %s", path, b)
		}
	}
}
