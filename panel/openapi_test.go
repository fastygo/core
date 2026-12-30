package panel_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/fastygo/core/panel"
)

// The committed document is generated; run with UPDATE_OPENAPI=1 to refresh it.
func TestOpenAPIDocumentMatchesRoutes(t *testing.T) {
	c, p := setup(t, true)
	doc := p.OpenAPI()
	var parsed map[string]any
	if err := json.Unmarshal(doc, &parsed); err != nil || parsed["openapi"] != "3.1.0" {
		t.Fatalf("not an OpenAPI 3.1 document: %v", err)
	}
	paths := parsed["paths"].(map[string]any)
	for _, want := range []string{"/admin/api/meta", "/admin/api/resources/{dataset}/{collection}/records", "/admin/api/uploads", "/admin/api/auth/login"} {
		if paths[want] == nil {
			t.Errorf("OpenAPI missing %s", want)
		}
	}
	file := filepath.Join("testdata", "openapi.json")
	if os.Getenv("UPDATE_OPENAPI") == "1" {
		if err := os.WriteFile(file, doc, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimSpace(want), bytes.TrimSpace(doc)) {
		t.Fatalf("OpenAPI drift: %s differs from the registered routes; run UPDATE_OPENAPI=1 go test ./panel -run TestOpenAPI", file)
	}
	c.login("admin", "admin@123")
	rec, _ := c.do(http.MethodGet, "/admin/api/openapi.json", nil)
	if rec.Code != http.StatusOK || !bytes.Equal(bytes.TrimSpace(rec.Body.Bytes()), bytes.TrimSpace(doc)) {
		t.Fatalf("served OpenAPI: %d", rec.Code)
	}
	anon := &client{t: t, h: p.Handler()}
	rec, _ = anon.do(http.MethodGet, "/admin/api/openapi.json", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous OpenAPI: %d, want 401", rec.Code)
	}
	_ = panel.MCPPath
}
