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

func TestManagedFieldsAreReadonly(t *testing.T) {
	raw := []byte(`{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"sales","collections":[{"name":"deals","fields":[{"name":"title","type":"string","required":true},{"name":"stage","type":"string"},{"name":"status","type":"string"},{"name":"pipeline","type":"string"}]},{"name":"audit_log","fields":[{"name":"action","type":"string"}]}]}`)
	res, err := Resources("sales", raw)
	if err != nil {
		t.Fatal(err)
	}
	var deals, audit Resource
	for _, r := range res {
		switch r.Collection {
		case "deals":
			deals = r
		case "audit_log":
			audit = r
		}
	}
	if deals.Readonly {
		t.Fatal("deals resource should stay writable")
	}
	for _, name := range []string{"stage", "status", "pipeline"} {
		f, ok := deals.Field(name)
		if !ok || !f.Readonly {
			t.Fatalf("deals.%s readonly = %v", name, f.Readonly)
		}
	}
	if f, _ := deals.Field("title"); f.Readonly {
		t.Fatal("deals.title should be writable")
	}
	if !audit.Readonly {
		t.Fatal("audit_log should be readonly")
	}
}
