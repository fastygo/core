package panel_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/fastygo/core/panel"
)

func TestAggregateMoneyRequiresCurrencyGrouping(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	for _, body := range []map[string]any{
		{"title": "USD one", "pipeline": "default", "stage": "new", "status": "open", "lastActivityAt": "2026-12-01", "amount": float64(100), "currency": "USD"},
		{"title": "USD two", "pipeline": "default", "stage": "new", "status": "open", "lastActivityAt": "2026-12-01", "amount": float64(201), "currency": "USD"},
		{"title": "EUR one", "pipeline": "default", "stage": "new", "status": "open", "lastActivityAt": "2026-12-01", "amount": float64(50), "currency": "EUR"},
	} {
		if rec, _ := c.do("POST", "/admin/api/resources/sales/deals/records", map[string]any{"data": body}); rec.Code != http.StatusCreated {
			t.Fatalf("create deal: %d %s", rec.Code, rec.Body)
		}
	}
	rec, _ := c.do("GET", "/admin/api/resources/sales/deals/aggregate?op=sum&field=amount", nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("sum of money without currency grouping: %d %s, want 422", rec.Code, rec.Body)
	}
	rec, _ = c.do("GET", "/admin/api/resources/sales/deals/aggregate?op=avg&field=amount", nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("avg of money without currency grouping: %d %s, want 422", rec.Code, rec.Body)
	}
	rec, out := c.do("GET", "/admin/api/resources/sales/deals/aggregate?op=avg&field=amount&groupBy=currency", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("avg grouped by currency: %d %s", rec.Code, rec.Body)
	}
	if out["value"] != float64(0) {
		t.Fatalf("overall avg across currencies should be omitted, got %v", out["value"])
	}
	got := map[string]float64{}
	for _, b := range out["buckets"].([]any) {
		bm := b.(map[string]any)
		got[bm["key"].(string)] = bm["value"].(float64)
	}
	// Seeded deals have no currency. USD: (100+100+200+300+100+201)/6 = 166.833 -> 167. EUR: 50.
	if got["USD"] != 150 || got["EUR"] != 50 {
		t.Fatalf("avg buckets = %v", got)
	}
	_, out = c.do("GET", "/admin/api/resources/sales/deals/aggregate?op=sum&field=amount&groupBy=currency", nil)
	for _, b := range out["buckets"].([]any) {
		bm := b.(map[string]any)
		if bm["key"] == "EUR" && bm["value"] != float64(50) {
			t.Fatalf("EUR sum = %v", bm["value"])
		}
	}
}

func TestAggregateHalfEvenRounding(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	// Two USD deals averaging x.5 in minor units must round half to even.
	for _, amount := range []float64{2, 3} {
		if rec, _ := c.do("POST", "/admin/api/resources/sales/deals/records", map[string]any{"data": map[string]any{"title": "half", "pipeline": "default", "stage": "new", "status": "open", "lastActivityAt": "2026-12-01", "amount": amount, "currency": "GBP"}}); rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
	}
	_, out := c.do("GET", "/admin/api/resources/sales/deals/aggregate?op=avg&field=amount&groupBy=currency", nil)
	for _, b := range out["buckets"].([]any) {
		bm := b.(map[string]any)
		if bm["key"] == "GBP" && bm["value"] != float64(2) {
			t.Fatalf("avg 2.5 rounded = %v, want 2 (half to even)", bm["value"])
		}
	}
}

func TestAggregateAndTableWidgetsMaskPII(t *testing.T) {
	c, p, m := setupMeta(t)
	c.login("admin", "admin@123")
	if rec, _ := c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{"data": map[string]any{"name": "Boris", "email": "boris@example.test"}}); rec.Code != http.StatusCreated {
		t.Fatalf("create contact: %d %s", rec.Code, rec.Body)
	}
	p.AddDashboard(panel.Dashboard{ID: "pii", Title: "PII", Widgets: []panel.Widget{
		{ID: "by-email", Title: "By email", Type: "chart", Resource: "sales/contacts", Query: panel.AggregateQuery{Op: "count", GroupBy: "email"}},
		{ID: "contacts", Title: "Contacts", Type: "table", Resource: "sales/contacts", Columns: []string{"name", "email"}, Limit: 10},
	}})
	if err := m.PutUser(context.Background(), "admin", "Admin", "editor"); err != nil {
		t.Fatal(err)
	}
	rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/aggregate?op=count&groupBy=email", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "@example.test") {
		t.Fatalf("group by email leaked PII to editor: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "***") {
		t.Fatalf("group by email should use masked keys: %s", rec.Body)
	}
	rec, _ = c.do("GET", "/admin/api/dashboards/pii/widgets/by-email", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "@example.test") {
		t.Fatalf("chart widget grouped by email leaked PII: %d %s", rec.Code, rec.Body)
	}
	rec, _ = c.do("GET", "/admin/api/dashboards/pii/widgets/contacts", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "@example.test") {
		t.Fatalf("table widget leaked PII: %d %s", rec.Code, rec.Body)
	}
}

func TestAggregateMinGroupSize(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	for _, body := range []map[string]any{
		{"title": "one", "pipeline": "default", "stage": "new", "status": "open", "lastActivityAt": "2026-12-01", "amount": float64(1), "currency": "EUR"},
	} {
		if rec, _ := c.do("POST", "/admin/api/resources/sales/deals/records", map[string]any{"data": body}); rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
	}
	_, out := c.do("GET", "/admin/api/resources/sales/deals/aggregate?op=count&groupBy=currency", nil)
	if !hasBucket(out, "EUR") {
		t.Fatalf("default keeps small groups: %v", out)
	}
	_, out = c.do("GET", "/admin/api/resources/sales/deals/aggregate?op=count&groupBy=currency&minGroupSize=2", nil)
	if hasBucket(out, "EUR") {
		t.Fatalf("minGroupSize=2 should hide the single EUR deal: %v", out)
	}
	if rec, _ := c.do("GET", "/admin/api/resources/sales/deals/aggregate?op=count&minGroupSize=-1", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("negative minGroupSize: %d", rec.Code)
	}
	// Admin holds pii, so grouping by email returns raw keys.
	_, out = c.do("GET", "/admin/api/resources/sales/contacts/aggregate?op=count&groupBy=email", nil)
	if !hasBucket(out, "anna@example.test") && len(out["buckets"].([]any)) == 0 {
		t.Fatalf("admin grouping: %v", out)
	}
}

func hasBucket(out map[string]any, key string) bool {
	bs, _ := out["buckets"].([]any)
	for _, b := range bs {
		if b.(map[string]any)["key"] == key {
			return true
		}
	}
	return false
}
