package panel_test

import (
	"testing"
)

func TestRelatedLabelsSearchAndCurrencyTotals(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	create := func(col, id string, data map[string]any) {
		t.Helper()
		rec, _ := c.do("POST", "/admin/api/resources/sales/"+col+"/records", map[string]any{"id": id, "data": data})
		if rec.Code != 201 {
			t.Fatalf("create %s: %d %s", col, rec.Code, rec.Body)
		}
	}
	create("activities", "a1", map[string]any{"dealId": "d1", "contactId": "c1", "kind": "call", "body": "Discussed plan", "occurredAt": "2026-12-30T04:35:00Z"})
	create("tasks", "t1", map[string]any{"dealId": "d1", "title": "Call back", "dueAt": "2026-12-28", "done": false})

	_, detail := c.do("GET", "/admin/api/resources/sales/deals/records/d1", nil)
	var activity map[string]any
	for _, g := range detail["related"].([]any) {
		group := g.(map[string]any)
		if group["resource"].(map[string]any)["collection"] == "activities" {
			recs := group["records"].([]any)
			if len(recs) > 0 {
				activity = recs[0].(map[string]any)["data"].(map[string]any)
			}
		}
	}
	if activity == nil || activity["dealId__label"] != "Website" || activity["contactId__label"] != "Anna" {
		t.Fatalf("related activity labels: %v", activity)
	}

	searchLabels := func(q string) []string {
		t.Helper()
		_, out := c.do("GET", "/admin/api/search?q="+q, nil)
		var labels []string
		for _, g := range out["groups"].([]any) {
			group := g.(map[string]any)
			if group["resource"].(map[string]any)["collection"] == "activities" {
				for _, r := range group["records"].([]any) {
					labels = append(labels, r.(map[string]any)["label"].(string))
				}
			}
		}
		return labels
	}
	for _, q := range []string{"Discussed", "a1", "Website"} {
		if l := searchLabels(q); len(l) != 1 || l[0] != "Website" {
			t.Errorf("search %q = %v, want [Website]", q, l)
		}
	}
	_, opts := c.do("GET", "/admin/api/resources/sales/activities/options", nil)
	if l := opts["options"].([]any)[0].(map[string]any)["label"]; l != "Website" {
		t.Errorf("activity option label = %v", l)
	}

	_, task := c.do("GET", "/admin/api/resources/sales/tasks/records/t1", nil)
	found := false
	for _, f := range task["resource"].(map[string]any)["fields"].([]any) {
		field := f.(map[string]any)
		if field["name"] == "dueAt" {
			found = true
			if field["control"] != "date" || field["column"] != "date" {
				t.Errorf("dueAt = %v", field)
			}
		}
	}
	if !found {
		t.Error("dueAt missing")
	}

	for id, cur := range map[string]string{"d1": "USD", "d2": "USD", "d3": "EUR"} {
		_, d := c.do("GET", "/admin/api/resources/sales/deals/records/"+id, nil)
		version := d["record"].(map[string]any)["version"]
		rec, _ := c.do("PATCH", "/admin/api/resources/sales/deals/records/"+id, map[string]any{"version": version, "data": map[string]any{"currency": cur}})
		if rec.Code != 200 {
			t.Fatalf("patch currency: %d %s", rec.Code, rec.Body)
		}
	}
	check := func(where string, v any) {
		t.Helper()
		m, _ := v.(map[string]any)
		if m["USD"] != float64(300) || m["EUR"] != float64(300) || len(m) != 2 {
			t.Errorf("%s currency totals = %v", where, v)
		}
	}
	for _, path := range []string{"/admin/api/resources/sales/deals/records", "/admin/api/resources/sales/deals/records?sort=title"} {
		_, out := c.do("GET", path, nil)
		ct, _ := out["currencyTotals"].(map[string]any)
		check(path, ct["amount"])
	}
	_, dash := c.do("GET", "/admin/api/dashboard", nil)
	for _, s := range dash["stats"].([]any) {
		stat := s.(map[string]any)
		if stat["resource"].(map[string]any)["collection"] == "deals" {
			check("dashboard", stat["sumByCurrency"])
		}
	}
}
