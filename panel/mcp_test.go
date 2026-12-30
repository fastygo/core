package panel_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

func mcpPost(t *testing.T, h http.Handler, c *client, body string, csrf bool) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, panel.MCPPath, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if c != nil && c.cookie != nil {
		req.AddCookie(c.cookie)
		if csrf {
			req.Header.Set("X-CSRF-Token", c.csrf)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func toolNames(out map[string]any) []string {
	res, _ := out["result"].(map[string]any)
	list, _ := res["tools"].([]any)
	var names []string
	for _, x := range list {
		m, _ := x.(map[string]any)
		names = append(names, m["name"].(string))
	}
	return names
}

func TestMCPToolsListCallAndAuth(t *testing.T) {
	c, p := setup(t, true)
	h := p.MCPHandler()

	w, _ := mcpPost(t, h, nil, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, false)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated tools/list: %d %s", w.Code, w.Body)
	}
	c.login("admin", "admin@123")
	w, _ = mcpPost(t, h, c, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, false)
	if w.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF: %d %s", w.Code, w.Body)
	}
	w, out := mcpPost(t, h, c, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, true)
	if w.Code != http.StatusOK || out["jsonrpc"] != "2.0" {
		t.Fatalf("tools/list: %d %s", w.Code, w.Body)
	}
	names := strings.Join(toolNames(out), ",")
	for _, want := range []string{"datasets.list", "records.list", "records.query", "records.create"} {
		if !strings.Contains(names, want) {
			t.Errorf("tools/list missing %s: %s", want, names)
		}
	}
	w, out = mcpPost(t, h, c, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"records.list","arguments":{"datasetId":"sales","collection":"contacts"}}}`, true)
	res, _ := out["result"].(map[string]any)
	recs, _ := res["records"].([]any)
	if w.Code != http.StatusOK || len(recs) != 3 {
		t.Fatalf("records.list: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "token_hash") || strings.Contains(w.Body.String(), "password") {
		t.Fatalf("MCP response leaks a hash: %s", w.Body)
	}
	_, out = mcpPost(t, h, c, `{"jsonrpc":"2.0","id":3,"method":"initialize"}`, true)
	if out["result"] == nil {
		t.Fatalf("initialize: %v", out)
	}
}

func TestMCPTenantIsolationAndPII(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	for _, ds := range []string{"acme", "beta"} {
		if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: ds, Name: ds, EntityModel: salesModel(t)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.CreateRecord(ctx, admin, "acme", "contacts", "ac1", map[string]any{"name": "Acme Alice", "email": "alice@acme.test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "beta", "contacts", "bc1", map[string]any{"name": "Beta Bob", "email": "bob@beta.test"}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")
	p := panel.New(svc, m, panel.Config{
		Media: st, Dev: true, Datasets: []string{"acme", "beta"},
		Tenancy: &panel.Tenancy{Of: func(_ context.Context, s meta.Session) []panel.Tenant {
			return []panel.Tenant{{ID: "acme", Name: "Acme", Datasets: []string{"acme"}}, {ID: "beta", Name: "Beta", Datasets: []string{"beta"}}}
		}},
	})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: p.Handler()}
	c.login("admin", "admin@123")
	h := p.MCPHandler()
	_, out := mcpPost(t, h, c, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"datasets.list","arguments":{}}}`, true)
	b, _ := json.Marshal(out)
	if !bytes.Contains(b, []byte(`"acme"`)) || bytes.Contains(b, []byte(`"beta"`)) {
		t.Fatalf("datasets.list should only show the active tenant: %s", b)
	}
	w, out := mcpPost(t, h, c, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"records.list","arguments":{"datasetId":"beta","collection":"contacts"}}}`, true)
	b, _ = json.Marshal(out)
	if bytes.Contains(b, []byte("Beta Bob")) {
		t.Fatalf("other tenant records leaked: %d %s", w.Code, b)
	}
}

func TestDefaultAgentScopesExcludePII(t *testing.T) {
	p := domain.DefaultAgentPrincipal("agent")
	if p.Has(domain.CapPIIRead) {
		t.Fatal("default agent scopes must not include pii.read")
	}
	for _, s := range []string{"users:read", "orders:read", "tokens:write"} {
		if p.Has(domain.Capability(s)) {
			t.Fatalf("default agent scopes include %s", s)
		}
	}
}

func TestMCPMasksPIIWithoutGrant(t *testing.T) {
	c, p, m := setupMeta(t)
	c.login("admin", "admin@123")
	if err := m.PutUser(context.Background(), "admin", "Admin", "editor"); err != nil {
		t.Fatal(err)
	}
	w, _ := mcpPost(t, p.MCPHandler(), c, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"records.list","arguments":{"datasetId":"sales","collection":"contacts"}}}`, true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Anna") {
		t.Fatalf("editor list: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "@") {
		t.Fatalf("PII email visible to editor without pii grant: %s", w.Body)
	}
	c.login("admin", "admin@123")
	w, _ = mcpPost(t, p.MCPHandler(), c, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"records.list","arguments":{"datasetId":"sales","collection":"contacts"}}}`, true)
	if !strings.Contains(w.Body.String(), "Anna") {
		t.Fatalf("admin list: %s", w.Body)
	}
}

func setupMeta(t *testing.T) (*client, *panel.Panel, *meta.Store) {
	t.Helper()
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, admin, "sales", "contacts", "c1", map[string]any{"name": "Anna", "email": "anna@example.test"}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	return &client{t: t, h: p.Handler()}, p, m
}
