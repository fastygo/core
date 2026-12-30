package panel_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/fastygo/core/panel"
)

func TestMediaAttachmentFieldRequiresTenantUpload(t *testing.T) {
	c, p := setup(t, true)
	p.AddFieldPresentation(panel.FieldPresentation{
		Dataset: "sales", Collection: "contacts",
		Fields: map[string]panel.FieldDisplayHint{"company": {Display: "media"}},
	})
	c.login("admin", "admin@123")
	rec, _ := uploadFile(t, c, "contract.txt", []byte("contract"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	var up map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &up)
	digest, _ := up["digest"].(string)
	if digest == "" {
		if u, ok := up["upload"].(map[string]any); ok {
			digest, _ = u["digest"].(string)
		}
	}
	if digest == "" {
		t.Fatalf("no digest in upload response: %s", rec.Body)
	}
	_, schema := c.do("GET", "/admin/api/meta", nil)
	if b, _ := json.Marshal(schema); !containsStr(string(b), "\"control\":\"media\"") {
		t.Fatalf("schema does not expose media control: %s", b)
	}
	if rec, _ := c.do("PATCH", "/admin/api/resources/sales/contacts/records/c1", map[string]any{"version": 1, "data": map[string]any{"company": "sha256:not-an-upload"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown digest accepted: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("PATCH", "/admin/api/resources/sales/contacts/records/c1", map[string]any{"version": 1, "data": map[string]any{"company": digest}}); rec.Code != http.StatusOK {
		t.Fatalf("tenant upload rejected: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{"data": map[string]any{"name": "X", "company": "sha256:missing"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("create with unknown digest: %d %s", rec.Code, rec.Body)
	}
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
