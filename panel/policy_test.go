package panel_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

func TestFieldPolicyMarksProcessManagedFields(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	model := []byte(`{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"shop","collections":[{"name":"orders","fields":[{"name":"title","type":"string","required":true},{"name":"state","type":"string"},{"name":"phase","type":"string"}]},{"name":"audit_log","fields":[{"name":"action","type":"string"}]}]}`)
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "shop", Name: "shop", EntityModel: model}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "shop", "orders", "o1", map[string]any{"title": "First", "state": "new", "phase": "draft"}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")

	resource := func(p *panel.Panel, collection string) map[string]any {
		c := &client{t: t, h: mountTestPanel(t, p, openTestAuthEnv(t, true))}
		c.login("admin", "admin@123")
		_, out := c.do("GET", "/admin/api/meta", nil)
		list, _ := out["resources"].([]any)
		for _, r := range list {
			rm := r.(map[string]any)
			if rm["collection"] == collection {
				return rm
			}
		}
		return nil
	}
	readonly := func(res map[string]any) map[string]bool {
		out := map[string]bool{}
		fields, _ := res["fields"].([]any)
		for _, f := range fields {
			fm := f.(map[string]any)
			ro, _ := fm["readonly"].(bool)
			out[fm["name"].(string)] = ro
		}
		return out
	}

	_, plain, _ := newTestPanel(t, svc, m, panel.Config{Dev: true, Media: st})
	_ = plain.SeedRoles(ctx)
	if ro := readonly(resource(plain, "orders")); ro["state"] || ro["phase"] {
		t.Fatalf("without policies no field is read-only: %v", ro)
	}

	managedClient, managed, _ := newTestPanel(t, svc, m, panel.Config{Dev: true, Media: st})
	_ = managed.SeedRoles(ctx)
	managed.AddFieldPolicy(panel.FieldPolicy{Collection: "orders", Fields: []string{"state", "phase"}})
	managed.AddFieldPolicy(panel.FieldPolicy{Dataset: "shop", Collection: "audit_log"})
	ro := readonly(resource(managed, "orders"))
	if !ro["state"] || !ro["phase"] || ro["title"] {
		t.Fatalf("policy fields = %v", ro)
	}
	if res := resource(managed, "audit_log"); res["readonly"] != true {
		t.Fatalf("collection policy should make audit_log read-only: %v", res)
	}

	c := managedClient
	c.login("admin", "admin@123")
	if rec, _ := c.do("PATCH", "/admin/api/resources/shop/orders/records/o1", map[string]any{"version": 1, "data": map[string]any{"state": "done", "title": "Changed"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("patch of a read-only field: %d %s, want 422", rec.Code, rec.Body)
	}
	got, err := svc.GetRecord(ctx, admin, "shop", "orders", "o1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Data["state"] != "new" || got.Data["title"] == "Changed" {
		t.Fatalf("managed field write was not rejected: %v", got.Data)
	}
}
