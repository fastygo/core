package panel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
)

func addProductDataset(t *testing.T, f *scopedFixture, id string, model string) {
	t.Helper()
	if _, err := f.svc.CreateDataset(context.Background(), domain.OfflinePrincipal{}, domain.Dataset{ID: id, Name: id, EntityModel: json.RawMessage(model)}); err != nil {
		t.Fatal(err)
	}
}

const productsJSON = `{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"catalog","collections":[
 {"name":"products","fields":[
   {"name":"team_id","type":"string"},
   {"name":"sku","type":"string","required":true,"uniqueWith":["team_id"]},
   {"name":"barcode","type":"string","uniqueWith":["kind"]},
   {"name":"kind","type":"string"},
   {"name":"attributes","type":"json"}],
  "attributesField":"attributes","attributeSets":[{"name":"basic","attributes":[
   {"name":"weight","title":"Weight","type":"integer","required":true},
   {"name":"color","title":"Color","type":"enum","options":[{"value":"red"},{"value":"blue"}]},
   {"name":"active","title":"Active","type":"boolean"}]}]}]}`

func productRequest(t *testing.T, f *scopedFixture, method, path string, data map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"data": data}
	if method == http.MethodPatch {
		body["version"] = 1
	}
	b, _ := json.Marshal(body)
	return f.do(method, path, b, "application/json")
}

func productMCP(t *testing.T, f *scopedFixture, ds, col string, data map[string]any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
		"name": "records.create", "arguments": map[string]any{"datasetId": ds, "collection": col, "data": data},
	}})
	req := httptest.NewRequest(http.MethodPost, MCPPath, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(f.cookie)
	req.Header.Set("X-CSRF-Token", f.csrf)
	setCookieTenantHeader(req, f.h)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("mcp: %d %s", w.Code, w.Body)
	}
	return out
}

func expectField422(t *testing.T, w *httptest.ResponseRecorder, field string) {
	t.Helper()
	var out struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != http.StatusUnprocessableEntity || out.Error.Fields[field] == "" {
		t.Fatalf("got %d %s, want 422 on %s", w.Code, w.Body, field)
	}
}

func expectMCPField(t *testing.T, out map[string]any, field string) {
	t.Helper()
	e, _ := out["error"].(map[string]any)
	data, _ := e["data"].(map[string]any)
	fields, _ := data["fields"].(map[string]any)
	if data["status"] != float64(422) || fields[field] == nil {
		t.Fatalf("MCP response %v, want 422 on %s", out, field)
	}
}

func TestUniqueWithTenantDuplicateReturnsFieldError(t *testing.T) {
	f := newScopedFixture(t)
	addProductDataset(t, f, "catalog", productsJSON)
	path := "/admin/api/resources/catalog/products/records"
	first := map[string]any{"sku": "A-1", "attributes": map[string]any{"weight": 2}}

	w := productRequest(t, f, "POST", path, first)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	expectField422(t, productRequest(t, f, "POST", path, first), "sku")
	expectMCPField(t, productMCP(t, f, "catalog", "products", first), "sku")

	w = productRequest(t, f, "POST", path, map[string]any{"sku": "A-2", "attributes": map[string]any{"weight": 3}})
	if w.Code != http.StatusCreated {
		t.Fatalf("second create: %d %s", w.Code, w.Body)
	}
	var created Row
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	expectField422(t, productRequest(t, f, "PATCH", path+"/"+created.ID, map[string]any{"sku": "A-1"}), "sku")

	// The same value is allowed in another tenant.
	f.tenant("beta")
	if w := productRequest(t, f, "POST", path, first); w.Code != http.StatusCreated {
		t.Fatalf("other tenant same value: %d %s", w.Code, w.Body)
	}
}

func TestTypedAttributeMismatchReturnsFieldError(t *testing.T) {
	f := newScopedFixture(t)
	addProductDataset(t, f, "catalog", productsJSON)
	path := "/admin/api/resources/catalog/products/records"
	bad := map[string]any{"sku": "B-1", "attributes": map[string]any{"weight": "heavy"}}
	expectField422(t, productRequest(t, f, "POST", path, bad), "attributes.weight")
	expectMCPField(t, productMCP(t, f, "catalog", "products", bad), "attributes.weight")

	w := productRequest(t, f, "POST", path, map[string]any{"sku": "B-2", "attributes": map[string]any{"weight": 1}})
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var created Row
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	expectField422(t, productRequest(t, f, "PATCH", path+"/"+created.ID, map[string]any{"attributes": map[string]any{"color": "green"}}), "attributes.color")

	res, err := f.p.Resource(scopedCtx("alpha"), "catalog", "products")
	if err != nil {
		t.Fatal(err)
	}
	attrs, _ := res.Field("attributes")
	if len(attrs.AttributeSets) != 1 || len(attrs.AttributeSets[0].Attributes) != 3 {
		t.Fatalf("attribute metadata = %+v", attrs.AttributeSets)
	}
	b, _ := json.Marshal(attrs)
	if !strings.Contains(string(b), "attributeSets") {
		t.Fatalf("attribute metadata is not sent to the Svelte form: %s", b)
	}
}

const globalUniqueJSON = `{"$schema":"urn:smarty-cab:entity:3","version":3,"name":"global","collections":[
 {"name":"codes","fields":[{"name":"team_id","type":"string"},{"name":"code","type":"string","unique":true}]}]
}`

func TestGlobalUniqueFailsPanelStartup(t *testing.T) {
	f := newScopedFixture(t)
	addProductDataset(t, f, "global", globalUniqueJSON)

	if err := f.p.CheckTenantUniqueness(context.Background()); err == nil || !strings.Contains(err.Error(), "uniqueWith") || !strings.Contains(err.Error(), "team_id") || !strings.Contains(err.Error(), "global/codes") {
		t.Fatalf("startup check: %v", err)
	}
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		New(f.svc, f.p.meta, f.p.cfg)
	}()
	err, _ := recovered.(error)
	if err == nil || !strings.Contains(err.Error(), "uniqueWith") {
		t.Fatalf("panel startup did not fail: %v", recovered)
	}

	// An explicitly shared collection may use a global unique field.
	cfg := f.p.cfg
	tenancy := *cfg.Tenancy
	tenancy.TenantScoped = map[string]bool{"global/codes": false}
	cfg.Tenancy = &tenancy
	p := New(f.svc, f.p.meta, cfg)
	if err := p.CheckTenantUniqueness(context.Background()); err != nil {
		t.Fatalf("shared collection: %v", err)
	}

	// Without column tenancy the constraint is allowed.
	cfg.Tenancy = nil
	New(f.svc, f.p.meta, cfg)
}

func TestUniqueViolationWithoutTenantKeyIsGeneric(t *testing.T) {
	f := newScopedFixture(t)
	addProductDataset(t, f, "catalog", productsJSON)
	path := "/admin/api/resources/catalog/products/records"
	first := map[string]any{"sku": "C-1", "barcode": "SECRET-1", "kind": "x", "attributes": map[string]any{"weight": 1}}
	if w := productRequest(t, f, "POST", path, first); w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}

	f.tenant("beta")
	second := map[string]any{"sku": "C-2", "barcode": "SECRET-1", "kind": "x", "attributes": map[string]any{"weight": 1}}
	w := productRequest(t, f, "POST", path, second)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), genericDuplicateMessage) {
		t.Fatalf("generic duplicate: %d %s", w.Code, w.Body)
	}
	for _, leak := range []string{"barcode", "SECRET-1", "entity_idx_", "fields", "exists"} {
		if strings.Contains(w.Body.String(), leak) {
			t.Fatalf("generic duplicate reveals %q: %s", leak, w.Body)
		}
	}

	out := productMCP(t, f, "catalog", "products", second)
	b, _ := json.Marshal(out)
	e, _ := out["error"].(map[string]any)
	data, _ := e["data"].(map[string]any)
	if e["message"] != genericDuplicateMessage || data["fields"] != nil || strings.Contains(string(b), "barcode") {
		t.Fatalf("MCP generic duplicate: %s", b)
	}

}

func TestCreateWithForeignTenantRecordIDSucceedsAndStaysIsolated(t *testing.T) {
	f := newScopedFixture(t)
	ctx := context.Background()
	if _, err := f.svc.CreateRecord(ctx, domain.OfflinePrincipal{}, "sales", "deals", "shared-id", map[string]any{"team_id": "beta", "title": "Beta"}); err != nil {
		t.Fatal(err)
	}
	// Per fastygo/server ADR-0028, record IDs are unique per tenant: creating the same ID in alpha succeeds.
	w := f.do("POST", "/admin/api/resources/sales/deals/records", []byte(`{"id":"shared-id","data":{"title":"Alpha"}}`), "application/json")
	if w.Code != http.StatusCreated {
		t.Fatalf("REST create with foreign tenant id: %d %s", w.Code, w.Body)
	}
	// A second create of the same ID in the same tenant still conflicts.
	dup := f.do("POST", "/admin/api/resources/sales/deals/records", []byte(`{"id":"shared-id","data":{"title":"Alpha2"}}`), "application/json")
	if dup.Code != http.StatusConflict {
		t.Fatalf("REST duplicate in same tenant: %d %s", dup.Code, dup.Body)
	}
	// Alpha reads its own record, not Beta's.
	got := f.do("GET", "/admin/api/resources/sales/deals/records/shared-id", nil, "")
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "Alpha") || strings.Contains(got.Body.String(), "Beta") {
		t.Fatalf("alpha read shared-id: %d %s", got.Code, got.Body)
	}
}
