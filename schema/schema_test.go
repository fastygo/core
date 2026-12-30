package schema

import (
	"testing"
)

func TestResourcesFromSalesFixture(t *testing.T) {
	rs, err := Resources("sales", salesModel(t))
	if err != nil {
		t.Fatal(err)
	}
	var deals *Resource
	for i := range rs {
		if rs[i].Collection == "deals" {
			deals = &rs[i]
		}
	}
	if deals == nil {
		t.Fatal("deals resource missing")
	}
	if deals.TitleField != "title" || deals.TabField != "status" {
		t.Fatalf("title %q tab %q", deals.TitleField, deals.TabField)
	}
	f, ok := deals.Field("contactId")
	if !ok || f.Control != "belongsTo" || f.Target != "contacts" {
		t.Fatalf("contactId: %+v", f)
	}
	if a, _ := deals.Field("amount"); a.Control != "number" {
		t.Fatalf("amount control %q", a.Control)
	}
}

func TestLabelsAndControls(t *testing.T) {
	if got := Label("lastActivityAt"); got != "Last activity at" {
		t.Fatalf("label %q", got)
	}
	if got := Label("audit_log"); got != "Audit log" {
		t.Fatalf("label %q", got)
	}
	for typ, want := range map[string]string{"money": "money", "decimal": "decimal", "manyToMany": "manyToMany", "boolean": "toggle", "enum": "select"} {
		if got := Control(typ); got != want {
			t.Fatalf("%s: %s", typ, got)
		}
	}
}

func TestSchemaDoesNotMarkFieldsReadonly(t *testing.T) {
	raw := []byte(`{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"shop","collections":[{"name":"orders","fields":[{"name":"title","type":"string","required":true},{"name":"state","type":"string"}]},{"name":"audit_log","fields":[{"name":"action","type":"string"}]}]}`)
	res, err := Resources("shop", raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Readonly {
			t.Fatalf("%s: schema derivation must not mark resources read-only", r.Collection)
		}
		for _, f := range r.Fields {
			if f.Readonly {
				t.Fatalf("%s.%s: schema derivation must not mark fields read-only", r.Collection, f.Name)
			}
		}
	}
}

func TestCollectionIconMetadata(t *testing.T) {
	raw := []byte(`{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"shop","collections":[{"name":"orders","icon":"shopping-bag","fields":[{"name":"title","type":"string"}]},{"name":"notes","fields":[{"name":"body","type":"string"}]}]}`)
	rs, err := Resources("shop", raw)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Resource{}
	for _, r := range rs {
		byName[r.Collection] = r
	}
	if byName["orders"].Icon != "shopping-bag" {
		t.Fatalf("expected shopping-bag, got %q", byName["orders"].Icon)
	}
	if byName["notes"].Icon != "database" {
		t.Fatalf("expected fallback database, got %q", byName["notes"].Icon)
	}
}
