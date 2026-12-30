package panel_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
	"github.com/fastygo/core/schema"
)

func TestUserDashboardsBuildShareAndRBAC(t *testing.T) {
	c, p, _ := setupMeta(t)
	c.login("admin", "admin@123")
	p.AddDashboard(panel.Dashboard{
		ID: "overview", Title: "Overview",
		Widgets: []panel.Widget{
			{ID: "contacts", Title: "Contacts", Type: "stat", Resource: "sales/contacts", Query: panel.AggregateQuery{Op: "count"}},
		},
	})

	rec, created := c.do("POST", "/admin/api/dashboards", map[string]any{
		"title":   "My board",
		"shared":  true,
		"widgets": []string{"overview/contacts"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create user dashboard: %d %s", rec.Code, rec.Body)
	}
	ud := created["dashboard"].(map[string]any)
	udID := ud["id"].(string)

	// Invalid widget key rejected with 422.
	if rec, _ := c.do("POST", "/admin/api/dashboards", map[string]any{
		"title": "Bad", "widgets": []string{"overview/missing"},
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad widget key: %d %s", rec.Code, rec.Body)
	}

	// List includes both built-in and user dashboard plus catalog.
	rec, list := c.do("GET", "/admin/api/dashboards", nil)
	if rec.Code != http.StatusOK || len(list["dashboards"].([]any)) != 2 || len(list["catalog"].([]any)) != 1 {
		t.Fatalf("list dashboards: %d %s", rec.Code, rec.Body)
	}

	// Widget on user dashboard runs through aggregator.
	rec, wOut := c.do("GET", "/admin/api/dashboards/"+udID+"/widgets/overview__contacts", nil)
	if rec.Code != http.StatusOK || wOut["result"].(map[string]any)["count"].(float64) < 1 {
		t.Fatalf("user dashboard widget: %d %s", rec.Code, rec.Body)
	}

	// Update and delete user dashboard.
	if rec, _ := c.do("PATCH", "/admin/api/dashboards/"+udID, map[string]any{"title": "Team board"}); rec.Code != http.StatusOK {
		t.Fatalf("patch dashboard: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("DELETE", "/admin/api/dashboards/"+udID, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete dashboard: %d %s", rec.Code, rec.Body)
	}
}

func TestCustomPagesMarkdownTableWidgetsAndForm(t *testing.T) {
	c, p, _ := setupMeta(t)
	c.login("admin", "admin@123")
	submitted := ""
	p.AddPage(panel.CustomPage{
		Slug:     "handbook",
		Title:    "Handbook",
		Markdown: "# Welcome\n\n- **Read** carefully\n\n<script>alert(1)</script>",
		Widgets: []panel.Widget{
			{ID: "contacts", Title: "Contacts", Type: "stat", Resource: "sales/contacts", Query: panel.AggregateQuery{Op: "count"}},
		},
		Table: &panel.PageTable{
			Columns: []string{"Key", "Value"},
			Rows: func(ctx context.Context, s meta.Session) ([][]string, error) {
				return [][]string{{"env", "test"}}, nil
			},
		},
		Form: &panel.PageForm{
			Fields:      []panel.PageField{{Name: "note", Label: "Note", Type: "text", Required: true}},
			SubmitLabel: "Send",
			OnSubmit: func(ctx context.Context, s meta.Session, values map[string]string) (string, error) {
				submitted = values["note"]
				return "Received", nil
			},
		},
	})

	rec, list := c.do("GET", "/admin/api/pages", nil)
	if rec.Code != http.StatusOK || len(list["pages"].([]any)) != 1 {
		t.Fatalf("pages list: %d %s", rec.Code, rec.Body)
	}
	rec, pg := c.do("GET", "/admin/api/pages/handbook", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("page get: %d %s", rec.Code, rec.Body)
	}
	htmlStr := pg["html"].(string)
	if !strings.Contains(htmlStr, "<h1>Welcome</h1>") || strings.Contains(htmlStr, "<script>") {
		t.Fatalf("unsafe or bad markdown html: %s", htmlStr)
	}
	if rec, _ := c.do("GET", "/admin/api/pages/handbook/widgets/contacts", nil); rec.Code != http.StatusOK {
		t.Fatalf("page widget: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("POST", "/admin/api/pages/handbook/submit", map[string]any{"values": map[string]string{}}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing required field: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("POST", "/admin/api/pages/handbook/submit", map[string]any{"values": map[string]string{"note": "hello"}}); rec.Code != http.StatusOK || submitted != "hello" {
		t.Fatalf("submit: %d %s submitted=%q", rec.Code, rec.Body, submitted)
	}
}

func TestCustomRowAndHeaderActions(t *testing.T) {
	c, p, _ := setupMeta(t)
	var gotHeaderInput string
	var gotRowID string
	p.AddAction(panel.CustomAction{
		Name: "sync", Label: "Sync all", Scope: "header", Collection: "contacts",
		Fields: []schema.ActionField{{Name: "source", Label: "Source", Required: true}},
		Run: func(_ context.Context, req panel.ActionRequest) (panel.ActionResult, error) {
			gotHeaderInput = req.Input["source"].(string)
			return panel.ActionResult{Message: "Synced from " + gotHeaderInput}, nil
		},
	})
	p.AddAction(panel.CustomAction{
		Name: "verify", Label: "Verify", Scope: "row", Collection: "contacts",
		Run: func(_ context.Context, req panel.ActionRequest) (panel.ActionResult, error) {
			gotRowID = req.RecordID
			return panel.ActionResult{Message: "Verified " + req.RecordID}, nil
		},
	})
	c.login("admin", "admin@123")

	// Missing required input returns 422.
	rec, _ := c.do("POST", "/admin/api/resources/sales/contacts/actions/sync", map[string]any{"input": map[string]any{}})
	if rec.Code != 422 {
		t.Fatalf("expected 422 for missing required action field, got %d %s", rec.Code, rec.Body)
	}
	// Valid header action succeeds.
	rec, out := c.do("POST", "/admin/api/resources/sales/contacts/actions/sync", map[string]any{"input": map[string]any{"source": "crm-api"}})
	if rec.Code != 200 || gotHeaderInput != "crm-api" || out["message"] != "Synced from crm-api" {
		t.Fatalf("header action failed: %d %s", rec.Code, rec.Body)
	}
	// Create a contact and run row action.
	rec, created := c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{"data": map[string]any{"name": "Ada"}})
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	id := created["id"].(string)
	rec, out = c.do("POST", "/admin/api/resources/sales/contacts/records/"+id+"/actions/verify", map[string]any{})
	if rec.Code != 200 || gotRowID != id {
		t.Fatalf("row action failed: %d %s", rec.Code, rec.Body)
	}
}

func TestApplicationSettings(t *testing.T) {
	c, p, m := setupMeta(t)
	p.AddSetting(panel.SettingDef{Key: "support_email", Label: "Support email", Type: "text", Default: "help@example.test"})
	c.login("admin", "admin@123")

	rec, out := c.do("GET", "/admin/api/settings", nil)
	if rec.Code != 200 {
		t.Fatalf("get settings: %d %s", rec.Code, rec.Body)
	}
	vals := out["values"].(map[string]any)
	if vals["support_email"] != "help@example.test" {
		t.Fatalf("expected default support_email, got %v", vals)
	}

	// Invalid timezone rejected with 422.
	rec, _ = c.do("PATCH", "/admin/api/settings", map[string]any{"values": map[string]string{"default_timezone": "Mars/Phobos"}})
	if rec.Code != 422 {
		t.Fatalf("expected 422 for invalid default_timezone, got %d %s", rec.Code, rec.Body)
	}

	// Valid update persists.
	rec, out = c.do("PATCH", "/admin/api/settings", map[string]any{"values": map[string]string{"site_name": "Acme Ops", "default_locale": "ru", "support_email": "ops@acme.test"}})
	if rec.Code != 200 {
		t.Fatalf("patch settings: %d %s", rec.Code, rec.Body)
	}
	vals = out["values"].(map[string]any)
	if vals["site_name"] != "Acme Ops" || vals["default_locale"] != "ru" {
		t.Fatalf("unexpected saved settings: %v", vals)
	}

	// Non-admin role forbidden.
	_ = m.PutUser(context.Background(), "admin", "Admin", "viewer")
	rec, _ = c.do("GET", "/admin/api/settings", nil)
	if rec.Code != 403 {
		t.Fatalf("expected 403 for viewer on settings, got %d %s", rec.Code, rec.Body)
	}
}
