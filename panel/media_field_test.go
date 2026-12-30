package panel_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/fastygo/core/panel"
	"github.com/fastygo/core/schema"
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

func TestGalleryRepeaterMarkdownAndFormLayoutMetadata(t *testing.T) {
	c, p, _ := setupMeta(t)
	p.AddFieldPresentation(panel.FieldPresentation{
		Collection: "contacts",
		FormLayout: "wizard",
		FormSections: []schema.FormSection{
			{ID: "basics", Title: "Basics", Fields: []string{"name", "email"}},
			{ID: "extra", Title: "Extra", Fields: []string{"phone", "company"}},
		},
		Fields: map[string]panel.FieldDisplayHint{
			"name":    {Section: "basics", Step: 1, Translatable: true},
			"email":   {Section: "basics", Step: 1, Display: "markdown"},
			"phone":   {Section: "extra", Step: 2, Display: "gallery", VisibleWhen: &schema.FieldCondition{Field: "name", NotEquals: ""}},
			"company": {Section: "extra", Step: 2, Display: "repeater", RepeaterFields: []schema.RepeaterField{{Name: "label", Label: "Label"}}},
		},
	})
	c.login("admin", "admin@123")

	rec, body := c.do("GET", "/admin/api/resources/sales/contacts/records?perPage=1", nil)
	if rec.Code != 200 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	resMap := body["resource"].(map[string]any)
	if resMap["formLayout"] != "wizard" {
		t.Fatalf("expected formLayout=wizard, got %v", resMap["formLayout"])
	}
	if secs, ok := resMap["formSections"].([]any); !ok || len(secs) != 2 {
		t.Fatalf("expected 2 formSections, got %v", resMap["formSections"])
	}

	// Gallery rejects unknown digest with 422.
	rec, _ = c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{
		"data": map[string]any{"name": "Ada", "phone": []string{"nonexistent-digest"}},
	})
	if rec.Code != 422 {
		t.Fatalf("expected 422 for unknown gallery digest, got %d %s", rec.Code, rec.Body)
	}

	// Repeater rejects non-array value with 422.
	rec, _ = c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{
		"data": map[string]any{"name": "Ada", "company": "not-an-array"},
	})
	if rec.Code != 422 {
		t.Fatalf("expected 422 for invalid repeater, got %d %s", rec.Code, rec.Body)
	}
}
