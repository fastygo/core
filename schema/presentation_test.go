package schema

import "testing"

func TestPresentationInference(t *testing.T) {
	raw := []byte(`{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"sales","collections":[{"name":"activities","fields":[{"name":"dealId","type":"string"},{"name":"kind","type":"string"},{"name":"occurredAt","type":"string"}]},{"name":"deals","fields":[{"name":"title","type":"string"},{"name":"amount","type":"number"},{"name":"currency","type":"string"},{"name":"status","type":"string"},{"name":"lastActivityAt","type":"string"}]}]}`)
	res, err := Resources("sales", raw)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"activities.dealId":     {"belongsTo", "belongsTo"},
		"activities.kind":       {"text", "badge"},
		"activities.occurredAt": {"datetime", "datetime"},
		"deals.amount":          {"number", "money"},
		"deals.status":          {"text", "badge"},
		"deals.lastActivityAt":  {"datetime", "datetime"},
		"deals.currency":        {"text", "text"},
	}
	for _, r := range res {
		for _, f := range r.Fields {
			if w, ok := want[r.Collection+"."+f.Name]; ok && (f.Control != w[0] || f.Column != w[1]) {
				t.Errorf("%s.%s = %s/%s, want %s/%s", r.Collection, f.Name, f.Control, f.Column, w[0], w[1])
			}
		}
	}
}
