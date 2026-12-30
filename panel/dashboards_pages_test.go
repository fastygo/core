package panel_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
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
