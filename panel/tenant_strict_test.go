package panel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

func TestStrictTenancyRejectsUnregisteredCollections(t *testing.T) {
	f := newScopedFixture(t)
	admin := meta.Session{UserID: "admin", Username: "admin", Role: "admin"}
	ctx := scopedCtx("alpha")

	for _, col := range []string{"deals", "contacts"} {
		if w := f.do("GET", "/admin/api/resources/sales/"+col+"/records", nil, ""); w.Code != http.StatusOK {
			t.Fatalf("registered collection %s: %d %s", col, w.Code, w.Body)
		}
	}

	mcp := func(tool, ds, col string) (map[string]any, string) {
		t.Helper()
		args := map[string]any{"datasetId": ds, "collection": col}
		if tool == "records.create" {
			args["data"] = map[string]any{"title": "x"}
		} else if tool == "records.query" {
			args["query"] = map[string]any{}
		}
		body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, MCPPath, strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(f.cookie)
		req.Header.Set("X-CSRF-Token", f.csrf)
		w := httptest.NewRecorder()
		f.p.MCPHandler().ServeHTTP(w, req)
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("mcp %s : %d %s", tool, w.Code, w.Body)
		}
		return out, w.Body.String()
	}

	for _, target := range [][2]string{{"sales", "unregistered"}, {"unknown", "deals"}} {
		ds, col := target[0], target[1]
		base := "/admin/api/resources/" + ds + "/" + col
		for _, path := range []string{"/records", "/records?trash=1", "/records/x", "/records/x/history", "/export.csv", "/export.xlsx"} {
			w := f.do("GET", base+path, nil, "")
			if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "tenant_unconfigured") {
				t.Errorf("GET %s: %d %s, want 403 tenant_unconfigured", base+path, w.Code, w.Body)
			}
		}
		w := f.do("POST", base+"/records", []byte(`{"data":{"title":"x"}}`), "application/json")
		if w.Code != http.StatusForbidden {
			t.Errorf("POST %s: %d %s, want 403", base, w.Code, w.Body)
		}

		for _, tool := range []string{"records.list", "records.query", "records.create"} {
			out, raw := mcp(tool, ds, col)
			e, _ := out["error"].(map[string]any)
			data, _ := e["data"].(map[string]any)
			if e["code"] != float64(-32000) || data["reason"] != "tenant_unconfigured" {
				t.Errorf("MCP %s %s/%s: %s, want -32000 tenant_unconfigured", tool, ds, col, raw)
			}
		}

		// The service itself enforces strict mode for the bound principal.
		pr := f.p.Principal(ctx, admin)
		if _, err := f.svc.ListRecords(context.Background(), pr, ds, col); !errors.Is(err, domain.ErrTenantUnconfigured) {
			t.Errorf("service %s/%s: %v, want ErrTenantUnconfigured", ds, col, err)
		}

		// Paths that bypass the service reject the collection as well.
		res := schema.Resource{Dataset: ds, Collection: col}
		if _, err := f.p.rows(ctx, admin, res, true); !errors.Is(err, domain.ErrTenantUnconfigured) {
			t.Errorf("trash %s/%s: %v", ds, col, err)
		}
		if err := f.p.restoreRows(ctx, res, nil, true, nil); !errors.Is(err, domain.ErrTenantUnconfigured) {
			t.Errorf("restore %s/%s: %v", ds, col, err)
		}
		hw := httptest.NewRecorder()
		hr := httptest.NewRequest(http.MethodGet, "/admin/r/"+ds+"/"+col, nil).WithContext(ctx)
		f.p.htmlResourceList(hw, hr, admin, ds, col)
		if hw.Code != http.StatusForbidden {
			t.Errorf("HTML %s/%s: %d, want 403", ds, col, hw.Code)
		}
	}

	if out, raw := mcp("records.list", "sales", "contacts"); out["error"] != nil {
		t.Errorf("MCP shared contacts: %s", raw)
	}

	// Snapshots and the conflicts list remain unavailable to tenant principals.
	pr := f.p.Principal(ctx, admin)
	if _, err := f.svc.ExportSnapshot(ctx, pr, "sales", 0); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("snapshot export: %v, want forbidden", err)
	}
	if err := f.svc.ApplySnapshot(ctx, pr, domain.Snapshot{DatasetID: "sales"}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("snapshot apply: %v, want forbidden", err)
	}
	if _, err := f.svc.SyncConflicts(ctx, pr, "sales"); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("conflicts: %v, want forbidden", err)
	}

	// Callers without a tenant are not affected by strict mode.
	if _, err := f.svc.ListRecords(context.Background(), domain.OfflinePrincipal{}, "sales", "unregistered"); errors.Is(err, domain.ErrTenantUnconfigured) {
		t.Errorf("offline caller got %v", err)
	}
	if _, err := f.p.Resource(context.Background(), "sales", "unregistered"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("caller without tenant: %v, want not found", err)
	}
}
