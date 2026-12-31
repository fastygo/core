package panel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"github.com/fastygo/server/pkg/domain"
)

func TestAttributeObjectsPreserveAbsenceNullAndDefaults(t *testing.T) {
	f := newScopedFixture(t)
	ctx := context.Background()
	model := map[string]any{
		"$schema": "urn:smarty-cab:entity:3", "version": 3, "name": "attrs",
		"collections": []any{map[string]any{
			"name": "items",
			"fields": []any{
				map[string]any{"name": "team_id", "type": "string"},
				map[string]any{"name": "name", "type": "string", "required": true},
				map[string]any{"name": "kind", "type": "string"},
				map[string]any{"name": "details", "type": "json", "nullable": true},
			},
			"attributesField":   "details",
			"attributeSetField": "kind",
			"attributeSets": []any{
				map[string]any{"name": "plain", "attributes": []any{map[string]any{"name": "label", "type": "string"}}},
				map[string]any{"name": "nullable", "attributes": []any{map[string]any{"name": "note", "type": "string", "nullable": true, "default": nil}}},
			},
		}},
	}
	raw, _ := json.Marshal(model)
	addProductDataset(t, f, "attrs", string(raw))
	base := "/admin/api/resources/attrs/items"
	get := func(name string) domain.Record {
		t.Helper()
		recs, err := f.svc.ListRecords(ctx, domain.OfflinePrincipal{}, "attrs", "items")
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			if r.Data["name"] == name {
				return r
			}
		}
		t.Fatalf("missing record %s", name)
		return domain.Record{}
	}
	type marker struct{}
	absent := marker{}
	check := func(name string, want any) {
		t.Helper()
		v, ok := get(name).Data["details"]
		if _, none := want.(marker); none {
			if ok {
				t.Fatalf("%s details = %#v, want absent", name, v)
			}
			return
		}
		if !ok || !reflect.DeepEqual(v, want) {
			t.Fatalf("%s details = %#v (present %v), want %#v", name, v, ok, want)
		}
	}

	cases := []struct {
		name string
		kind string
		in   any
		want any
	}{
		{"absent", "plain", absent, absent},
		{"null", "plain", nil, nil},
		{"empty", "plain", map[string]any{}, map[string]any{}},
		{"default", "nullable", absent, map[string]any{"note": nil}},
	}
	f.p.cfg.HTMLRuntime = true
	for _, c := range cases {
		data := map[string]any{"name": c.name, "kind": c.kind}
		if _, none := c.in.(marker); !none {
			data["details"] = c.in
		}
		if w := productRequest(t, f, "POST", base+"/records", data); w.Code != http.StatusCreated {
			t.Fatalf("%s create: %d %s", c.name, w.Code, w.Body)
		}
		check(c.name, c.want)
		rec := get(c.name)
		form := url.Values{"csrf": {f.csrf}, "name": {c.name}, "kind": {c.kind}, "_attributes.details": {"1"}, "details.label": {""}}
		if w := f.do("POST", "/admin/r/attrs/items/"+rec.ID+"/edit", []byte(form.Encode()), "application/x-www-form-urlencoded"); w.Code != http.StatusSeeOther {
			t.Fatalf("%s HTML edit: %d %s", c.name, w.Code, w.Body)
		}
		check(c.name, c.want)
	}

	for i, data := range []map[string]any{
		{"name": "mcp-absent", "kind": "plain"},
		{"name": "mcp-null", "kind": "plain", "details": nil},
	} {
		if out := productMCP(t, f, "attrs", "items", data); out["error"] != nil {
			t.Fatalf("MCP %d: %v", i, out)
		}
		if i == 0 {
			check("mcp-absent", absent)
		} else {
			check("mcp-null", nil)
		}
	}

	csv := "name,kind,details\ncsv-absent,plain,\ncsv-null,plain,null\ncsv-default,nullable,\n"
	if w := f.do("POST", base+"/import.csv", []byte(csv), "text/csv"); w.Code != http.StatusOK {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
	check("csv-absent", absent)
	check("csv-null", nil)
	check("csv-default", map[string]any{"note": nil})

	for _, kind := range []string{"plain", "nullable"} {
		name := "html-" + kind
		form := url.Values{"csrf": {f.csrf}, "name": {name}, "kind": {kind}, "_attributes.details": {"1"}}
		if w := f.do("POST", "/admin/r/attrs/items/new", []byte(form.Encode()), "application/x-www-form-urlencoded"); w.Code != http.StatusSeeOther {
			t.Fatalf("HTML create: %d %s", w.Code, w.Body)
		}
		if kind == "plain" {
			check(name, absent)
		} else {
			check(name, map[string]any{"note": nil})
		}
	}
}
