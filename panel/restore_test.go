package panel_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func flat(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestBackupIncludesPanelDataAndRestores(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	if rec, _ := c.do("POST", "/admin/api/views", map[string]any{"resource": "sales/deals", "name": "Open deals", "query": "status=open"}); rec.Code >= 300 {
		t.Fatalf("view: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("PATCH", "/admin/api/profile", map[string]any{"timezone": "Europe/Moscow", "displayName": "Before"}); rec.Code >= 300 {
		t.Fatalf("profile: %d %s", rec.Code, rec.Body)
	}
	patchC1 := func(name string) {
		_, cur := c.do("GET", "/admin/api/resources/sales/contacts/records/c1", nil)
		if rec, _ := c.do("PATCH", "/admin/api/resources/sales/contacts/records/c1", map[string]any{"version": cur["record"].(map[string]any)["version"], "data": map[string]any{"name": name}}); rec.Code >= 300 {
			t.Fatalf("patch: %d %s", rec.Code, rec.Body)
		}
	}
	patchC1("Anna saved")
	if rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/records/c1", nil); rec.Code >= 300 {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	rec, bk := c.do("POST", "/admin/api/plugins/backups", nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("backup: %d %s", rec.Code, rec.Body)
	}
	name := bk["name"].(string)
	rec, _ = c.do("GET", "/admin/api/plugins/backups/"+name, nil)
	for _, key := range []string{"\"views\"", "\"notifications\"", "\"profiles\"", "Open deals", "Europe/Moscow"} {
		if !strings.Contains(rec.Body.String(), key) {
			t.Fatalf("backup missing %s: %s", key, rec.Body)
		}
	}

	patchC1("Anna changed")
	c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{"id": "c9", "data": map[string]any{"name": "Later"}})
	c.do("DELETE", "/admin/api/resources/sales/contacts/records/c2", nil)
	_, views := c.do("GET", "/admin/api/views?resource=sales/deals", nil)
	for _, v := range views["views"].([]any) {
		c.do("DELETE", "/admin/api/views/"+v.(map[string]any)["id"].(string), nil)
	}
	c.do("PATCH", "/admin/api/profile", map[string]any{"timezone": "UTC", "displayName": "After"})

	if rec, _ := c.do("POST", "/admin/api/plugins/backups/"+name+"/restore", nil); rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	_, one := c.do("GET", "/admin/api/resources/sales/contacts/records/c1", nil)
	if !strings.Contains(flat(one), "Anna saved") {
		t.Fatalf("c1 not restored: %v", one)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/records/c9", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("record created after backup still present: %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/records/c2", nil); rec.Code != http.StatusOK {
		t.Fatalf("record deleted after backup not restored: %d %s", rec.Code, rec.Body)
	}
	_, views = c.do("GET", "/admin/api/views?resource=sales/deals", nil)
	if !strings.Contains(flat(views), "Open deals") {
		t.Fatalf("views not restored: %v", views)
	}
	_, prof := c.do("GET", "/admin/api/profile", nil)
	if !strings.Contains(flat(prof), "Europe/Moscow") {
		t.Fatalf("profile not restored: %v", prof)
	}
	if rec, _ := c.do("POST", "/admin/api/plugins/backups/missing.json/restore", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing backup restore: %d", rec.Code)
	}
}
