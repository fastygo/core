package panel_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

func TestTaxonomyRejectsParentCycles(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	model := json.RawMessage(`{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"site","collections":[{"name":"categories","fields":[{"name":"title","type":"string","required":true},{"name":"parent","type":"string"},{"name":"position","type":"integer"}]}]}`)
	if _, err := svc.CreateDataset(ctx, domain.OfflinePrincipal{}, domain.Dataset{ID: "site", Name: "site", EntityModel: model}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: p.Handler()}
	if code := c.login("admin", "admin@123"); code != 200 {
		t.Fatalf("login %d", code)
	}
	base := "/admin/api/resources/site/categories/records"
	for _, rec := range []map[string]any{
		{"id": "a", "data": map[string]any{"title": "A"}},
		{"id": "b", "data": map[string]any{"title": "B", "parent": "a"}},
		{"id": "c", "data": map[string]any{"title": "C", "parent": "b"}},
	} {
		if w, out := c.do(http.MethodPost, base, rec); w.Code != 201 {
			t.Fatalf("create %v: %d %v", rec, w.Code, out)
		}
	}
	version := func(id string) float64 {
		_, out := c.do(http.MethodGet, base+"/"+id, nil)
		rec, _ := out["record"].(map[string]any)
		v, _ := rec["version"].(float64)
		return v
	}
	if w, _ := c.do(http.MethodPatch, base+"/a", map[string]any{"version": version("a"), "data": map[string]any{"parent": "a"}}); w.Code != 422 {
		t.Fatalf("self parent: %d", w.Code)
	}
	if w, _ := c.do(http.MethodPatch, base+"/a", map[string]any{"version": version("a"), "data": map[string]any{"parent": "c"}}); w.Code != 422 {
		t.Fatalf("indirect cycle: %d", w.Code)
	}
	if w, out := c.do(http.MethodPatch, base+"/c", map[string]any{"version": version("c"), "data": map[string]any{"parent": "a"}}); w.Code != 200 {
		t.Fatalf("valid move: %d %v", w.Code, out)
	}
	if w, _ := c.do(http.MethodPost, base, map[string]any{"id": "d", "data": map[string]any{"title": "D", "parent": "d"}}); w.Code != 422 {
		t.Fatalf("self parent on create: %d", w.Code)
	}
}
