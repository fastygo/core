package panel_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/fastygo/core/meta"
)

func TestHistoryNeverKeepsPII(t *testing.T) {
	c, p, m := setupMeta(t)
	c.login("admin", "admin@123")
	ctx := context.Background()
	rec, created := c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{"data": map[string]any{"name": "Pia", "email": "pia-secret@example.test", "phone": "+70001112233"}})
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	id := created["id"].(string)
	if id == "" {
		if r, ok := created["record"].(map[string]any); ok {
			id = r["id"].(string)
		}
	}
	_, cur := c.do("GET", "/admin/api/resources/sales/contacts/records/"+id, nil)
	ver := cur["record"].(map[string]any)["version"]
	if rec, _ := c.do("PATCH", "/admin/api/resources/sales/contacts/records/"+id, map[string]any{"version": ver, "data": map[string]any{"email": "pia-new@example.test"}}); rec.Code != 200 {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	check := func(label string) {
		t.Helper()
		rec, out := c.do("GET", "/admin/api/resources/sales/contacts/records/"+id+"/history", nil)
		body := rec.Body.String()
		if rec.Code != 200 || strings.Contains(body, "example.test") || strings.Contains(body, "70001112233") {
			t.Fatalf("%s admin history holds PII: %d %s", label, rec.Code, body)
		}
		if !strings.Contains(body, "\"changed\":true") {
			t.Fatalf("%s history should mark the PII change: %s", label, body)
		}
		_ = out
	}
	// Simulate rows written before the rule, then scrub them once.
	if err := m.AddHistory(ctx, "default", "admin", "sales", "contacts", id, "updated",
		map[string]any{"email": "legacy-secret@example.test"}, map[string]any{"email": "legacy-new@example.test"}); err != nil {
		t.Fatal(err)
	}
	check("admin")
	if err := m.PutUser(ctx, "admin", "Admin", "editor"); err != nil {
		t.Fatal(err)
	}
	rec, _ = c.do("GET", "/admin/api/resources/sales/contacts/records/"+id+"/history", nil)
	if strings.Contains(rec.Body.String(), "pia-") || strings.Contains(rec.Body.String(), "\"email\"") {
		t.Fatalf("editor history exposes PII field: %d %s", rec.Code, rec.Body)
	}
	if err := m.PutUser(ctx, "admin", "Admin", "admin"); err != nil {
		t.Fatal(err)
	}

	if err := p.ScrubHistoryPII(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := m.AllHistoryRows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if strings.Contains(row.Before+row.After, "example.test") || strings.Contains(row.Before+row.After, "70001112233") {
			t.Fatalf("stored history still holds PII: %+v", row)
		}
	}

	if rec, _ := c.do("DELETE", "/admin/api/resources/sales/contacts/records/"+id, nil); rec.Code >= 300 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	rows, _ = m.AllHistoryRows(ctx)
	for _, row := range rows {
		if strings.Contains(row.Before+row.After, "example.test") {
			t.Fatalf("history after delete holds PII: %+v", row)
		}
	}
	rec, _ = c.do("GET", "/admin/api/resources/sales/contacts/export.csv", nil)
	if strings.Contains(rec.Body.String(), "pia-") {
		t.Fatalf("export holds deleted contact PII")
	}
	rec, bk := c.do("POST", "/admin/api/plugins/backups", nil)
	if rec.Code != 201 {
		t.Fatalf("backup: %d %s", rec.Code, rec.Body)
	}
	rec, _ = c.do("GET", "/admin/api/plugins/backups/"+bk["name"].(string), nil)
	if strings.Contains(rec.Body.String(), "pia-") || strings.Contains(rec.Body.String(), "70001112233") {
		t.Fatalf("backup holds deleted contact PII: %s", rec.Body)
	}
	_ = json.Marshal
	_ = meta.DefaultTenant
}

func TestProfileRejectsInvalidTimezone(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	if rec, _ := c.do("PATCH", "/admin/api/profile", map[string]any{"timezone": "Mars/Olympus"}); rec.Code != 422 || !strings.Contains(rec.Body.String(), "timezone") {
		t.Fatalf("invalid timezone: %d %s", rec.Code, rec.Body)
	}
	_, prof := c.do("GET", "/admin/api/profile", nil)
	if strings.Contains(flat(prof), "Mars") {
		t.Fatalf("invalid timezone saved: %v", prof)
	}
}
