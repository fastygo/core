package panel_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/core/meta"
)

func mcpBearerPost(t *testing.T, h http.Handler, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestMCPAPIKeysLifecycleScopesPIIAndRevocation(t *testing.T) {
	c, p, m := setupMeta(t)
	ctx := context.Background()
	c.login("admin", "admin@123")

	// 1. Create a read-only key WITHOUT pii.read.
	rec, created := c.do("POST", "/admin/api/plugins/mcp/keys", map[string]any{
		"name":          "CI read bot",
		"scopes":        []string{"records.read"},
		"expiresInDays": 30,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create key: %d %s", rec.Code, rec.Body)
	}
	token, _ := created["token"].(string)
	if !strings.HasPrefix(token, "fmk_") || len(token) < 20 {
		t.Fatalf("unexpected token format: %q", token)
	}
	keyObj := created["key"].(map[string]any)
	keyID := keyObj["id"].(string)
	if keyObj["ending"] != token[len(token)-4:] {
		t.Fatalf("ending = %v, want %s", keyObj["ending"], token[len(token)-4:])
	}

	// 2. Listing keys never reveals the raw token or digest.
	rec, list := c.do("GET", "/admin/api/plugins/mcp/keys", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), token) || strings.Contains(rec.Body.String(), "digest") {
		t.Fatalf("list keys leaked secret or digest: %d %s", rec.Code, rec.Body)
	}
	if len(list["keys"].([]any)) != 1 {
		t.Fatalf("expected 1 key, got %v", list)
	}

	// 3. Read-only key can list contacts, sees Anna, does NOT see PII email.
	w := mcpBearerPost(t, p.MCPHandler(), token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"records.list","arguments":{"datasetId":"sales","collection":"contacts"}}}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Anna") {
		t.Fatalf("bearer read failed: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "anna@example.test") {
		t.Fatalf("key without pii.read leaked PII: %s", w.Body)
	}

	// 4. Read-only key cannot create records.
	w = mcpBearerPost(t, p.MCPHandler(), token, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"records.create","arguments":{"datasetId":"sales","collection":"contacts","data":{"name":"Blocked"}}}}`)
	if !strings.Contains(w.Body.String(), "forbidden") {
		t.Fatalf("read-only key was allowed to create: %d %s", w.Code, w.Body)
	}

	// 5. Key with explicit pii.read CAN read PII (for admin role).
	rec, piiCreated := c.do("POST", "/admin/api/plugins/mcp/keys", map[string]any{
		"name":   "PII reader",
		"scopes": []string{"records.read", "pii.read"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pii key: %d %s", rec.Code, rec.Body)
	}
	piiToken := piiCreated["token"].(string)
	w = mcpBearerPost(t, p.MCPHandler(), piiToken, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"records.list","arguments":{"datasetId":"sales","collection":"contacts"}}}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "anna@example.test") {
		t.Fatalf("key with pii.read did not receive PII: %d %s", w.Code, w.Body)
	}

	// 6. Revoking a key immediately blocks it with 401.
	if rec, _ := c.do("DELETE", "/admin/api/plugins/mcp/keys/"+keyID, nil); rec.Code != http.StatusOK {
		t.Fatalf("revoke key: %d %s", rec.Code, rec.Body)
	}
	w = mcpBearerPost(t, p.MCPHandler(), token, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"records.list","arguments":{"datasetId":"sales","collection":"contacts"}}}`)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked key accepted: %d %s", w.Code, w.Body)
	}

	// 7. Expired key returns 401.
	expToken := "fmk_expired_test_token_1234567890"
	if err := m.PutMCPKey(ctx, meta.MCPKey{
		ID:        "mcpk_expired",
		TenantID:  "default",
		Name:      "Expired",
		UserID:    "admin",
		Owner:     "Admin",
		Role:      "admin",
		Digest:    sha256Hex(expToken),
		Ending:    "7890",
		Scopes:    []string{"records.read"},
		ExpiresAt: time.Now().UTC().Add(-time.Hour),
		CreatedAt: time.Now().UTC().Add(-2 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	w = mcpBearerPost(t, p.MCPHandler(), expToken, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"records.list","arguments":{"datasetId":"sales","collection":"contacts"}}}`)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expired key accepted: %d %s", w.Code, w.Body)
	}

	// 8. Non-PII role cannot mint a pii.read key.
	if err := m.PutUser(ctx, "admin", "Admin", "editor"); err != nil {
		t.Fatal(err)
	}
	if rec, _ := c.do("POST", "/admin/api/plugins/mcp/keys", map[string]any{
		"name":   "Sneaky",
		"scopes": []string{"records.read", "pii.read"},
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("editor minted pii.read key: %d %s", rec.Code, rec.Body)
	}
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
