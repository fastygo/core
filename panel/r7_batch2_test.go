package panel_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

func TestR7Batch2_MultiRolesUnionAndRecordPolicy(t *testing.T) {
	c, p := setup(t, true)
	c.login("admin", "admin@123")

	// Create two narrow roles and assign both to editor.
	rw, _ := c.do("PUT", "/admin/api/roles/deals_reader", map[string]any{
		"label":  "Deals Reader",
		"grants": map[string][]string{"sales/deals": {"read"}},
	})
	if rw.Code != http.StatusOK {
		t.Fatalf("create role1: %d %s", rw.Code, rw.Body.String())
	}
	rw, _ = c.do("PUT", "/admin/api/roles/contacts_writer", map[string]any{
		"label":  "Contacts Writer",
		"grants": map[string][]string{"sales/contacts": {"read", "create"}},
	})
	if rw.Code != http.StatusOK {
		t.Fatalf("create role2: %d %s", rw.Code, rw.Body.String())
	}
	rw, _ = c.do("PUT", "/admin/api/users/editor", map[string]any{
		"name":  "Editor",
		"roles": []string{"deals_reader", "contacts_writer"},
	})
	if rw.Code != http.StatusOK {
		t.Fatalf("assign multi roles: %d %s", rw.Code, rw.Body.String())
	}

	// Add per-record policy on deals: non-admins may only read deals with stage != "secret".
	p.AddRecordPolicy("sales", "deals", func(ctx context.Context, s meta.Session, op string, rec panel.Row) bool {
		return rec.Data["stage"] != "lost"
	})

	// Create a "lost" deal as admin.
	rw, created := c.do("POST", "/admin/api/resources/sales/deals/records", map[string]any{
		"data": map[string]any{"title": "Hidden Lost Deal", "stage": "lost", "pipeline": "enterprise", "status": "open", "lastActivityAt": "2026-01-01T00:00:00Z", "amount": 500},
	})
	if rw.Code != http.StatusCreated {
		t.Fatalf("create lost deal: %d %s", rw.Code, rw.Body.String())
	}
	lostID := created["id"].(string)

	// Impersonate editor (now has deals_reader + contacts_writer).
	rw, _ = c.do("POST", "/admin/api/plugins/impersonate", map[string]any{"username": "editor"})
	if rw.Code != http.StatusOK {
		t.Fatalf("impersonate editor: %d %s", rw.Code, rw.Body.String())
	}

	// Union of grants: can create contacts AND read deals.
	rw, _ = c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{
		"data": map[string]any{"name": "MultiRole Contact", "company": "Acme"},
	})
	if rw.Code != http.StatusCreated {
		t.Fatalf("multi-role create contact: %d %s", rw.Code, rw.Body.String())
	}

	// Per-record policy blocks reading the lost deal directly (403) and filters it from list.
	rw, _ = c.do("GET", "/admin/api/resources/sales/deals/records/"+lostID, nil)
	if rw.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on policy-denied deal, got %d %s", rw.Code, rw.Body.String())
	}
	rw, listBody := c.do("GET", "/admin/api/resources/sales/deals/records", nil)
	if rw.Code != http.StatusOK {
		t.Fatalf("list deals: %d", rw.Code)
	}
	for _, raw := range listBody["records"].([]any) {
		if raw.(map[string]any)["id"] == lostID {
			t.Fatalf("policy-denied deal %s leaked into list", lostID)
		}
	}
}

func uploadSmallPNG(t *testing.T, c *client) *httptest.ResponseRecorder {
	t.Helper()
	// Valid 1x1 PNG
	png := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
		0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde, 0x00, 0x00, 0x00,
		0x0c, 0x49, 0x44, 0x41, 0x54, 0x08, 0xd7, 0x63, 0xf8, 0xcf, 0xc0, 0x00,
		0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d, 0xb0, 0x00, 0x00, 0x00,
		0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "dot.png")
	_, _ = fw.Write(png)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/admin/api/uploads", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(c.cookie)
	req.Header.Set("X-CSRF-Token", c.csrf)
	rw := httptest.NewRecorder()
	c.h.ServeHTTP(rw, req)
	return rw
}

func TestR7Batch2_PrivateMediaFieldAndUploadRateLimit(t *testing.T) {
	c, p := setup(t, true)
	c.login("admin", "admin@123")

	// Upload an image and attach its digest to a contact's company field marked Private.
	rw := uploadSmallPNG(t, c)
	if rw.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rw.Code, rw.Body.String())
	}
	var up map[string]any
	_ = json.Unmarshal(rw.Body.Bytes(), &up)
	digest := up["digest"].(string)

	p.SetFieldPrivate("sales", "contacts", "company")
	p.AddRecordPolicy("sales", "contacts", func(ctx context.Context, s meta.Session, op string, rec panel.Row) bool {
		return rec.Data["name"] != "Secret Owner"
	})
	rw, _ = c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{
		"data": map[string]any{"name": "Secret Owner", "company": digest},
	})
	if rw.Code != http.StatusCreated {
		t.Fatalf("create contact: %d %s", rw.Code, rw.Body.String())
	}

	// Viewer cannot read the owning record, so GET /api/uploads/{digest} returns 403.
	rw, _ = c.do("POST", "/admin/api/plugins/impersonate", map[string]any{"username": "viewer"})
	if rw.Code != http.StatusOK {
		t.Fatalf("impersonate viewer: %d %s", rw.Code, rw.Body.String())
	}
	rw, _ = c.do("GET", "/admin/api/uploads/"+digest, nil)
	if rw.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on private media for unauthorized viewer, got %d %s", rw.Code, rw.Body.String())
	}

	// Stop impersonating and test per-user 60/min upload rate limit -> HTTP 429.
	c.login("admin", "admin@123")
	got429 := false
	for i := 0; i < 65; i++ {
		rw = uploadSmallPNG(t, c)
		if rw.Code == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("expected HTTP 429 after exceeding 60 uploads/minute")
	}
}
