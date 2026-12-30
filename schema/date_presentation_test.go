package schema

import (
	"testing"
)

func TestDateOnlyPresentation(t *testing.T) {
	salesRes, err := Resources("sales", salesModel(t))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Field{}
	for _, r := range salesRes {
		for _, f := range r.Fields {
			got[r.Collection+"."+f.Name] = f
		}
	}
	for key, want := range map[string]string{"tasks.dueAt": "date", "activities.occurredAt": "datetime", "deals.lastActivityAt": "datetime"} {
		if f := got[key]; f.Control != want || f.Column != want {
			t.Errorf("%s = %s/%s, want %s", key, f.Control, f.Column, want)
		}
	}

	raw := []byte(`{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"x","collections":[{"name":"events","fields":[
	{"name":"startsAt","type":"string","format":"date"},
	{"name":"endsAt","type":"string","default":"2026-12-28"},
	{"name":"dueAt","type":"string","format":"date-time"},
	{"name":"birthDate","type":"string"},
	{"name":"day","type":"date"},
	{"name":"customAt","type":"string"},
	{"name":"exact","type":"datetime"}
	]}]}`)
	res, err := Resources("x", raw)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"startsAt": "date", "endsAt": "date", "dueAt": "datetime", "birthDate": "date", "day": "date", "customAt": "datetime", "exact": "datetime"}
	for _, f := range res[0].Fields {
		if f.Control != want[f.Name] {
			t.Errorf("%s control = %s, want %s", f.Name, f.Control, want[f.Name])
		}
	}

	refined := RefineTemporal(res[0], []map[string]any{
		{"customAt": "2026-12-28", "exact": "2026-12-28", "dueAt": "2026-12-28", "endsAt": "2026-12-28"},
	})
	for name, w := range map[string]string{"customAt": "date", "exact": "datetime", "dueAt": "datetime", "endsAt": "date"} {
		f, _ := refined.Field(name)
		if f.Control != w || f.Column != w {
			t.Errorf("refined %s = %s/%s, want %s", name, f.Control, f.Column, w)
		}
	}
	if f, _ := res[0].Field("customAt"); f.Control != "datetime" {
		t.Error("RefineTemporal mutated the original resource")
	}
}
