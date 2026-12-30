package panel_test

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fastygo/core/panel"
)

func TestCSVImportAndXLSXExport(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")

	// Import CSV contacts
	csvBody := "name,company\nAlice,Beta\nBob,Gamma\n"
	req := httptest.NewRequest("POST", "/admin/api/resources/sales/contacts/import.csv", strings.NewReader(csvBody))
	req.Header.Set("Content-Type", "text/csv")
	req.AddCookie(c.cookie)
	req.Header.Set("X-CSRF-Token", c.csrf)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"imported":2`) {
		t.Fatalf("import csv: %d %s", rec.Code, rec.Body)
	}

	// Export XLSX deals
	xrec, _ := c.do("GET", "/admin/api/resources/sales/deals/export.xlsx", nil)
	if xrec.Code != 200 {
		t.Fatalf("export xlsx: %d", xrec.Code)
	}
	zr, err := zip.NewReader(bytes.NewReader(xrec.Body.Bytes()), int64(xrec.Body.Len()))
	if err != nil {
		t.Fatalf("invalid xlsx zip: %v", err)
	}
	hasSheet := false
	for _, f := range zr.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			hasSheet = true
		}
	}
	if !hasSheet {
		t.Fatal("xlsx missing sheet1.xml")
	}
}

func TestSavedViewsNotificationsProfileExternalPluginAndMCP(t *testing.T) {
	c, p := setup(t, true)
	p.RegisterPlugin(panel.ExternalPlugin{
		Name:  "custom_status",
		Label: "Custom Status",
		Icon:  "puzzle",
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"custom":true}`))
		}),
	})
	c.login("admin", "admin@123")

	// Saved views CRUD
	rec, created := c.do("POST", "/admin/api/views", map[string]any{
		"resource": "sales/deals", "name": "Open deals", "query": "tab=open", "shared": true,
	})
	if rec.Code != 201 {
		t.Fatalf("create view: %d %s", rec.Code, rec.Body)
	}
	rec, list := c.do("GET", "/admin/api/views?resource=sales/deals", nil)
	if rec.Code != 200 || len(list["views"].([]any)) != 1 {
		t.Fatalf("list views: %d %v", rec.Code, list)
	}
	rec, _ = c.do("DELETE", "/admin/api/views/"+created["id"].(string), nil)
	if rec.Code != 200 {
		t.Fatalf("delete view: %d", rec.Code)
	}

	// Notifications
	if err := p.Notify(context.Background(), "admin", "Backup ready", "Saved 1 MB", "/p/backups"); err != nil {
		t.Fatal(err)
	}
	rec, notifs := c.do("GET", "/admin/api/notifications", nil)
	if rec.Code != 200 || notifs["unread"].(float64) < 1 {
		t.Fatalf("notifications: %d %v", rec.Code, notifs)
	}
	rec, _ = c.do("POST", "/admin/api/notifications/read-all", nil)
	if rec.Code != 200 {
		t.Fatalf("read-all: %d", rec.Code)
	}
	_, notifs = c.do("GET", "/admin/api/notifications", nil)
	if notifs["unread"].(float64) != 0 {
		t.Fatalf("expected 0 unread, got %v", notifs["unread"])
	}

	// Profile
	rec, _ = c.do("PATCH", "/admin/api/profile", map[string]any{
		"displayName": "Alex Admin", "email": "alex@example.com", "locale": "ru", "timezone": "Europe/Moscow",
	})
	if rec.Code != 200 {
		t.Fatalf("patch profile: %d %s", rec.Code, rec.Body)
	}
	rec, prof := c.do("GET", "/admin/api/profile", nil)
	if rec.Code != 200 || prof["profile"].(map[string]any)["displayName"] != "Alex Admin" {
		t.Fatalf("get profile: %d %v", rec.Code, prof)
	}

	// External plugin
	rec, ext := c.do("GET", "/admin/api/plugins/ext/custom_status", nil)
	if rec.Code != 200 || ext["custom"] != true {
		t.Fatalf("ext plugin: %d %v", rec.Code, ext)
	}

	// Deeper MCP call respecting RBAC
	rec, mcpOut := c.do("POST", "/admin/api/plugins/mcp/call", map[string]any{"tool": "list_resources"})
	if rec.Code != 200 || len(mcpOut["result"].([]any)) == 0 {
		t.Fatalf("mcp list_resources: %d %v", rec.Code, mcpOut)
	}
	rec, mcpQ := c.do("POST", "/admin/api/plugins/mcp/call", map[string]any{
		"tool": "query_records", "args": map[string]any{"dataset": "sales", "collection": "deals", "limit": 2},
	})
	if rec.Code != 200 || len(mcpQ["result"].(map[string]any)["records"].([]any)) != 2 {
		t.Fatalf("mcp query_records: %d %v", rec.Code, mcpQ)
	}
}
