package panel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
)

func TestEmptyOptionalUniqueFieldsBecomeNull(t *testing.T) {
	f := newScopedFixture(t)
	ctx := context.Background()
	admin := domain.OfflinePrincipal{}
	model := map[string]any{
		"$schema": "urn:smarty-cab:entity:3", "version": 3, "name": "uniq",
		"collections": []any{map[string]any{"name": "items", "fields": []any{
			map[string]any{"name": "team_id", "type": "string"},
			map[string]any{"name": "name", "type": "string", "required": true},
			map[string]any{"name": "code", "type": "string", "uniqueWith": []string{"team_id"}},
			map[string]any{"name": "email", "type": "string"},
			map[string]any{"name": "note", "type": "string"},
			map[string]any{"name": "requiredCode", "type": "string", "required": true, "uniqueWith": []string{"team_id"}},
		}}},
	}
	raw, _ := json.Marshal(model)
	addProductDataset(t, f, "uniq", string(raw))
	spec := domain.IndexSpec{Name: "items_email", Collection: "items", Fields: []string{"email"}, Unique: true,
		Normalize: map[string]string{"email": domain.NormalizeLower}}
	if err := f.svc.EnsureIndex(ctx, admin, "uniq", spec); err != nil {
		t.Fatal(err)
	}
	f.p.cfg.IndexLister = func(context.Context, string) ([]domain.IndexSpec, error) {
		return []domain.IndexSpec{spec}, nil
	}

	list := func() []domain.Record {
		t.Helper()
		recs, err := f.svc.ListRecords(ctx, admin, "uniq", "items")
		if err != nil {
			t.Fatal(err)
		}
		return recs
	}
	find := func(name string) domain.Record {
		t.Helper()
		for _, rec := range list() {
			if rec.Data["name"] == name {
				return rec
			}
		}
		t.Fatalf("record %q not found", name)
		return domain.Record{}
	}
	cleared := func(name string) {
		t.Helper()
		rec := find(name)
		for _, k := range []string{"code", "email"} {
			if v := rec.Data[k]; v != nil {
				t.Fatalf("%s.%s = %#v, want null or absent", name, k, v)
			}
		}
		if rec.Data["team_id"] != "alpha" {
			t.Fatalf("%s lost tenant: %v", name, rec.Data)
		}
	}
	payload := func(name, email string) map[string]any {
		return map[string]any{"name": name, "code": "", "email": email, "note": "", "requiredCode": name}
	}
	base := "/admin/api/resources/uniq/items"

	// REST create and patch.
	for _, n := range []string{"rest1", "rest2"} {
		if w := productRequest(t, f, "POST", base+"/records", payload(n, "")); w.Code != http.StatusCreated {
			t.Fatalf("REST create: %d %s", w.Code, w.Body)
		}
		cleared(n)
	}
	for _, n := range []string{"rest1", "rest2"} {
		rec := find(n)
		b, _ := json.Marshal(map[string]any{"version": rec.Version, "data": map[string]any{"code": "c-" + n, "email": n + "@example.test"}})
		if w := f.do("PATCH", base+"/records/"+rec.ID, b, "application/json"); w.Code != http.StatusOK {
			t.Fatalf("set values: %d %s", w.Code, w.Body)
		}
		rec = find(n)
		b, _ = json.Marshal(map[string]any{"version": rec.Version, "data": map[string]any{"code": "", "email": "  "}})
		if w := f.do("PATCH", base+"/records/"+rec.ID, b, "application/json"); w.Code != http.StatusOK {
			t.Fatalf("REST patch: %d %s", w.Code, w.Body)
		}
		cleared(n)
	}

	// MCP create.
	for _, n := range []string{"mcp1", "mcp2"} {
		data := payload(n, "")
		data["note"] = ""
		out := productMCP(t, f, "uniq", "items", data)
		if out["error"] != nil {
			t.Fatalf("MCP create: %v", out)
		}
		cleared(n)
		if find(n).Data["note"] != "" {
			t.Fatalf("MCP changed a non-unique empty field: %v", find(n).Data)
		}
	}

	// Intake.
	if err := f.svc.RegisterMutationBinding(ctx, admin, "uniq", domain.MutationBinding{Name: "form", Collection: "items"}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"intake1", "intake2"} {
		env := domain.IntakeEnvelope{SourceDatasetID: "web", Payload: payload(n, "")}
		env.Payload["team_id"] = "alpha"
		if _, _, err := f.p.SubmitIntake(scopedCtx("alpha"), admin, "uniq", "form", env); err != nil {
			t.Fatalf("intake: %v", err)
		}
		cleared(n)
		if env.Payload["code"] != "" {
			t.Fatal("intake mutated the caller's payload")
		}
	}

	// CSV import.
	csv := "name,code,email,requiredCode\nimport1,,,import1\nimport2,,,import2\n"
	if w := f.do("POST", base+"/import.csv", []byte(csv), "text/csv"); w.Code != http.StatusOK {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
	cleared("import1")
	cleared("import2")

	// HTML create and edit.
	f.p.cfg.HTMLRuntime = true
	for _, n := range []string{"html1", "html2"} {
		form := url.Values{"csrf": {f.csrf}, "name": {n}, "code": {"c-" + n}, "email": {n + "@example.test"}, "requiredCode": {n}}
		if w := f.do("POST", "/admin/r/uniq/items/new", []byte(form.Encode()), "application/x-www-form-urlencoded"); w.Code != http.StatusSeeOther {
			t.Fatalf("HTML create: %d %s", w.Code, w.Body)
		}
		form.Set("code", "")
		form.Set("email", "")
		rec := find(n)
		if w := f.do("POST", "/admin/r/uniq/items/"+rec.ID+"/edit", []byte(form.Encode()), "application/x-www-form-urlencoded"); w.Code != http.StatusSeeOther {
			t.Fatalf("HTML edit: %d %s", w.Code, w.Body)
		}
		cleared(n)
	}

	// Required unique fields are not turned into null.
	bad := payload("required", "")
	bad["requiredCode"] = ""
	input, changed := f.p.normalizeUniqueEmpty(ctx, "uniq", "items", bad, false)
	if !changed || input["requiredCode"] != "" {
		t.Fatalf("required field normalization: changed=%v data=%v", changed, input)
	}
	if out := productMCP(t, f, "uniq", "items", bad); out["error"] == nil {
		t.Fatalf("MCP accepted an empty required field: %v", out)
	}

	// Non-empty duplicates still conflict.
	first := payload("dup1", "same@example.test")
	first["code"] = "same"
	if w := productRequest(t, f, "POST", base+"/records", first); w.Code != http.StatusCreated {
		t.Fatalf("create duplicate source: %d %s", w.Code, w.Body)
	}
	second := payload("dup2", "")
	second["code"] = "same"
	expectField422(t, productRequest(t, f, "POST", base+"/records", second), "code")
	if !strings.Contains(find("dup1").Data["code"].(string), "same") {
		t.Fatal("non-empty value changed")
	}
}
