package panel_test

import (
	"strings"
	"testing"

	"github.com/fastygo/core/panel"
)

func TestFieldPresentationSetsBadgesAndFilters(t *testing.T) {
	c, p := setup(t, true)
	c.login("admin", "admin@123")
	fields := func(collection string) map[string]map[string]any {
		_, out := c.do("GET", "/admin/api/meta", nil)
		got := map[string]map[string]any{}
		for _, r := range out["resources"].([]any) {
			rm := r.(map[string]any)
			if rm["dataset"] == "sales" && rm["collection"] == collection {
				for _, f := range rm["fields"].([]any) {
					fm := f.(map[string]any)
					got[fm["name"].(string)] = fm
				}
			}
		}
		return got
	}
	if f := fields("contacts")["company"]; f["column"] != "text" || f["filterable"] != nil {
		t.Fatalf("without hints company = %v", f)
	}

	p.AddFieldPresentation(panel.FieldPresentation{
		Dataset:     "sales",
		Collection:  "contacts",
		Fields:      map[string]panel.FieldDisplayHint{"company": {Display: "badge", Filterable: true}},
		FilterOrder: []string{"company", "name"},
	})
	p.AddFieldPresentation(panel.FieldPresentation{
		Dataset:    "another",
		Collection: "contacts",
		Fields:     map[string]panel.FieldDisplayHint{"name": {Display: "badge", Filterable: true}},
	})
	p.AddFieldPolicy(panel.FieldPolicy{Collection: "contacts", Fields: []string{"company"}})

	got := fields("contacts")
	f := got["company"]
	if f["column"] != "badge" || f["filterable"] != true || f["filterOrder"] != float64(0) || f["readonly"] != true {
		t.Fatalf("company with hints = %v", f)
	}
	if f := got["name"]; f["column"] != "text" || f["filterable"] != nil || f["filterOrder"] != float64(1) {
		t.Fatalf("name = %v", f)
	}
	if f := fields("deals")["title"]; f["column"] != "text" || f["filterable"] != nil {
		t.Fatalf("hint leaked to another collection: %v", f)
	}
}

func TestPresentationMetadataExposesChoicesAndFormats(t *testing.T) {
	c, p := setup(t, true)
	c.login("admin", "admin@123")
	p.AddFieldPresentation(panel.FieldPresentation{
		Dataset: "sales", Collection: "deals",
		Fields: map[string]panel.FieldDisplayHint{
			"stage": {Display: "badge", Filterable: true, FilterChoices: []string{"new", "qualified", "proposal", "won", "lost"}},
		},
	})
	_, out := c.do("GET", "/admin/api/meta", nil)
	got := map[string]map[string]any{}
	for _, r := range out["resources"].([]any) {
		rm := r.(map[string]any)
		if rm["dataset"] == "sales" && rm["collection"] == "deals" {
			for _, f := range rm["fields"].([]any) {
				fm := f.(map[string]any)
				got[fm["name"].(string)] = fm
			}
		}
	}
	if ch, _ := got["stage"]["filterChoices"].([]any); len(ch) != 5 {
		t.Fatalf("stage filterChoices = %v", got["stage"])
	}
	if got["amount"]["format"] != "money" || got["amount"]["currencyField"] != "currency" {
		t.Fatalf("amount = %v", got["amount"])
	}
	if f := got["lastActivityAt"]["format"]; f != "datetime" && f != "date" {
		t.Fatalf("lastActivityAt = %v", got["lastActivityAt"])
	}
	if strings.Contains(string(p.OpenAPI()), `"filterChoices"`) == false {
		t.Fatal("OpenAPI lacks filterChoices")
	}
}
