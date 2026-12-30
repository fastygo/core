package panel_test

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/fastygo/core/panel"
	"github.com/fastygo/core/sanitize"
)

func TestMarkdownSanitizedInRecordsAndExports(t *testing.T) {
	payloads := []struct {
		name      string
		input     string
		forbidden []string
	}{
		{"script", "<script>alert('xss')</script>after", []string{"<script", "alert('xss')"}},
		{"javascript link", "[bad](javascript:alert(1))", []string{"javascript:"}},
		{"javascript uppercase", "[bad](JaVaScRiPt:alert(1))", []string{"javascript:"}},
		{"javascript entity", "[bad](javascript&#58;alert(1))", []string{"javascript"}},
		{"image onerror", "<img src=x onerror=alert(1)>after", []string{"onerror"}}, // safe <img> is kept for EditorY figures; the handler is dropped
		{"raw html", "<div class=\"raw\">inside</div><a href=\"javascript:alert(1)\" onclick=\"alert(2)\">link</a><b>bold tag</b>", []string{"<div", "onclick", "<b>", "javascript:"}},
		{"reference link", "[bad][ref]\n[ref]: javascript:alert(1)", []string{"javascript:"}},
	}
	for _, legacy := range []bool{false, true} {
		for _, tc := range payloads {
			name := tc.name
			if legacy {
				name += " legacy"
			}
			t.Run(name, func(t *testing.T) {
				c, p, _ := setupMeta(t)
				c.login("admin", "admin@123")
				register := func() {
					p.AddFieldPresentation(panel.FieldPresentation{
						Dataset: "sales", Collection: "contacts",
						Fields: map[string]panel.FieldDisplayHint{"company": {Display: "markdown"}},
					})
				}
				if !legacy {
					register()
				}
				input := "# Title\n\n**safe** [ok](https://example.test)\n\n" + tc.input
				rec, created := c.do("POST", "/admin/api/resources/sales/contacts/records", map[string]any{"id": "md1", "data": map[string]any{"name": "Markdown", "company": input}})
				if rec.Code != http.StatusCreated {
					t.Fatalf("create: %d %s", rec.Code, rec.Body)
				}
				if legacy {
					register()
				}
				var check func(string, any)
				check = func(where string, v any) {
					t.Helper()
					switch x := v.(type) {
					case string:
						low := strings.ToLower(x)
						for _, f := range tc.forbidden {
							if strings.Contains(low, strings.ToLower(f)) {
								t.Errorf("%s still contains %q: %s", where, f, x)
							}
						}
					case []any:
						for _, e := range x {
							check(where, e)
						}
					case map[string]any:
						for _, e := range x {
							check(where, e)
						}
					}
				}
				find := func(list []any) map[string]any {
					t.Helper()
					for _, item := range list {
						row := item.(map[string]any)
						if row["id"] == "md1" {
							return row["data"].(map[string]any)
						}
					}
					t.Fatal("record md1 not found")
					return nil
				}
				base := "/admin/api/resources/sales/contacts/"
				if !legacy {
					check("create", created["data"])
				}
				rec, detail := c.do("GET", base+"records/md1", nil)
				if rec.Code != 200 {
					t.Fatalf("detail: %d %s", rec.Code, rec.Body)
				}
				data := detail["record"].(map[string]any)["data"].(map[string]any)
				check("detail", []any{data["company"], data["company__html"]})
				html, _ := data["company__html"].(string)
				if !strings.Contains(html, "<h1>Title</h1>") || !strings.Contains(html, "<strong>safe</strong>") || !strings.Contains(html, "href=\"https://example.test\"") {
					t.Errorf("safe Markdown was not rendered: %q", html)
				}
				for _, path := range []string{base + "records", base + "records?sort=id", base + "export.json"} {
					rec, out := c.do("GET", path, nil)
					if rec.Code != 200 {
						t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
					}
					d := find(out["records"].([]any))
					check(path, []any{d["company"], d["company__html"]})
				}
				rec, _ = c.do("GET", base+"export.csv", nil)
				if rec.Code != 200 {
					t.Fatalf("csv: %d %s", rec.Code, rec.Body)
				}
				rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(rec.Body.String(), "\ufeff"))).ReadAll()
				if err != nil {
					t.Fatal(err)
				}
				seen := false
				for _, row := range rows[1:] {
					if row[0] == "md1" {
						seen = true
						for i, col := range rows[0] {
							if col == "company" {
								check("csv", row[i])
								if !strings.Contains(row[i], "**safe**") {
									t.Errorf("csv lost safe Markdown: %q", row[i])
								}
							}
						}
					}
				}
				if !seen {
					t.Fatal("csv export missing record")
				}
				rec, preview := c.do("POST", "/admin/api/markdown/preview", map[string]any{"markdown": input})
				if rec.Code != 200 {
					t.Fatalf("preview: %d %s", rec.Code, rec.Body)
				}
				b, _ := json.Marshal(preview)
				var decoded map[string]any
				_ = json.Unmarshal(b, &decoded)
				check("preview", decoded)
			})
		}
	}
}

func TestMarkdownSanitizerRemovesUnsafeRenderedHTML(t *testing.T) {
	in := "<p onclick=\"alert(1)\">text</p><script>alert(2)</script><a href=\"javascript:alert(3)\">bad</a><img src=x onerror=\"alert(4)\"><a href=\"//evil.test\">x</a>"
	got := sanitize.HTML(in)
	for _, bad := range []string{"onclick", "<script", "javascript:", "onerror", "evil.test"} {
		if strings.Contains(got, bad) {
			t.Errorf("sanitized HTML contains %q: %s", bad, got)
		}
	}
	if !strings.Contains(got, "<p>text</p>") {
		t.Errorf("allowed element lost: %s", got)
	}
}
