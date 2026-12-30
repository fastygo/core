package panel_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

func TestMCPAPIKeyGenerationAndPublicPrefixLookup(t *testing.T) {
	c, p, m := setupMeta(t)
	ctx := context.Background()
	c.login("admin", "admin@123")
	create := func(name string) (string, map[string]any) {
		t.Helper()
		rec, out := c.do("POST", "/admin/api/plugins/mcp/keys", map[string]any{"name": name})
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		return out["token"].(string), out["key"].(map[string]any)
	}
	token, key := create("one")
	other, _ := create("two")
	prefix := key["prefix"].(string)
	if !strings.HasPrefix(prefix, "fmk_") || !strings.HasPrefix(token, prefix+".") {
		t.Fatalf("token does not start with its public prefix %q", prefix)
	}
	secret := strings.TrimPrefix(token, prefix+".")
	raw, err := hex.DecodeString(secret)
	if err != nil || len(raw) < 16 {
		t.Fatalf("secret must contain at least 128 random bits, got %d bytes (%v)", len(raw), err)
	}
	otherPrefix, otherSecret, _ := strings.Cut(other, ".")
	if otherPrefix == prefix || otherSecret == secret {
		t.Fatal("two keys share a prefix or secret")
	}
	found, err := m.FindMCPKeyByPrefix(ctx, prefix)
	if err != nil || found.ID != key["id"] {
		t.Fatalf("lookup by public prefix: %+v %v", found, err)
	}
	if found.Digest != sha256Hex(token) {
		t.Fatalf("stored digest is not the SHA-256 of the key")
	}
	listed, _ := json.Marshal(found)
	if strings.Contains(string(listed), secret) || strings.Contains(string(listed), found.Digest) {
		t.Fatal("serialized key exposes secret or hash")
	}

	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"records.list","arguments":{"datasetId":"sales","collection":"contacts"}}}`
	status := func(tok string) int { return mcpBearerPost(t, p.MCPHandler(), tok, body).Code }
	if got := status(token); got != http.StatusOK {
		t.Fatalf("valid key: %d", got)
	}
	for name, tok := range map[string]string{
		"wrong secret":   prefix + "." + otherSecret,
		"unknown prefix": "fmk_0000000000000000." + secret,
		"prefix only":    prefix + ".",
		"truncated":      token[:len(token)-1],
		"malformed":      prefix + "." + strings.Repeat("z", len(secret)),
	} {
		if got := status(tok); got != http.StatusUnauthorized {
			t.Errorf("%s: got %d, want 401", name, got)
		}
	}

	legacy := "fmk_legacyTokenWithoutPublicPrefix1234"
	if err := m.PutMCPKey(ctx, meta.MCPKey{
		ID: "mcpk_legacy", TenantID: "default", Name: "legacy", UserID: "admin", Owner: "Admin", Role: "admin",
		Digest: sha256Hex(legacy), Ending: "1234", Scopes: []string{"records.read"},
		ExpiresAt: time.Now().UTC().Add(time.Hour), CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if got := status(legacy); got != http.StatusOK {
		t.Fatalf("legacy key: %d", got)
	}
}

func TestMCPAPIKeyPIIRequiresExplicitOptIn(t *testing.T) {
	c, p, _ := setupMeta(t)
	c.login("admin", "admin@123")
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"records.list","arguments":{"datasetId":"sales","collection":"contacts"}}}`
	cases := []struct {
		name string
		body map[string]any
		want bool
	}{
		{"omitted scopes", map[string]any{}, false},
		{"empty scopes", map[string]any{"scopes": []string{}}, false},
		{"all non-PII scopes", map[string]any{"scopes": []string{"records.read", "records.write", "modules.call"}}, false},
		{"explicit false", map[string]any{"allowPii": false}, false},
		{"explicit field", map[string]any{"scopes": []string{"records.read"}, "allowPii": true}, true},
		{"field only", map[string]any{"allowPii": true}, true},
		{"explicit scope", map[string]any{"scopes": []string{"records.read", "pii.read"}}, true},
	}
	for _, tc := range cases {
		tc.body["name"] = tc.name
		rec, out := c.do("POST", "/admin/api/plugins/mcp/keys", tc.body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", tc.name, rec.Code, rec.Body)
		}
		got := false
		for _, sc := range out["key"].(map[string]any)["scopes"].([]any) {
			if sc == "pii.read" {
				got = true
			}
		}
		if got != tc.want {
			t.Errorf("%s: pii.read = %v, want %v", tc.name, got, tc.want)
		}
		w := mcpBearerPost(t, p.MCPHandler(), out["token"].(string), list)
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "anna@example.test") != tc.want {
			t.Errorf("%s: unexpected PII response: %d %s", tc.name, w.Code, w.Body)
		}
	}
	for _, body := range []map[string]any{
		{"name": "wildcard", "scopes": []string{"*"}},
		{"name": "contradiction", "scopes": []string{"records.read", "pii.read"}, "allowPii": false},
	} {
		if rec, _ := c.do("POST", "/admin/api/plugins/mcp/keys", body); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%v: got %d, want 422", body["name"], rec.Code)
		}
	}
}
