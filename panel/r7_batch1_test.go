package panel_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fastygo/core/panel"
	"github.com/fastygo/core/schema"
)

func TestR7Batch1_XLSXVisibleColumns(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")

	rec, _ := c.do("GET", "/admin/api/resources/sales/deals/export.xlsx?columns=title,stage,nonexistent", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("export.xlsx: %d %s", rec.Code, rec.Body.String())
	}

	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	var sheetXML string
	for _, f := range zr.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open sheet: %v", err)
			}
			b, _ := io.ReadAll(rc)
			_ = rc.Close()
			sheetXML = string(b)
		}
	}
	if !strings.Contains(sheetXML, "<t>title</t>") || !strings.Contains(sheetXML, "<t>stage</t>") {
		t.Fatalf("expected title and stage headers, got: %s", sheetXML)
	}
	if strings.Contains(sheetXML, "<t>amount</t>") {
		t.Fatalf("unexpected hidden column amount in xlsx: %s", sheetXML)
	}
}

func uploadMultipartCSV(t *testing.T, c *client, path, csvBody string, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "import.csv")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte(csvBody))
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(c.cookie)
	req.Header.Set("X-CSRF-Token", c.csrf)
	rw := httptest.NewRecorder()
	c.h.ServeHTTP(rw, req)
	return rw
}

func TestR7Batch1_ImportDryRunAndAtomic(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")

	_, before := c.do("GET", "/admin/api/resources/sales/contacts/records", nil)
	initialTotal := int(before["total"].(float64))

	// Dry run with 1 valid row and 1 invalid row (missing required name)
	csvMixed := "name,company\nValid Person,Acme\n,NoNameCo\n"
	rw := uploadMultipartCSV(t, c, "/admin/api/resources/sales/contacts/import.csv", csvMixed, map[string]string{"dryRun": "1"})
	if rw.Code != http.StatusOK {
		t.Fatalf("dryRun: %d %s", rw.Code, rw.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rw.Body.Bytes(), &out)
	if out["dryRun"] != true || out["valid"] != float64(1) || out["imported"] != float64(0) || out["failed"] != float64(1) {
		t.Fatalf("unexpected dryRun result: %+v", out)
	}

	// Atomic import with mixed rows should import 0 records.
	rw = uploadMultipartCSV(t, c, "/admin/api/resources/sales/contacts/import.csv", csvMixed, map[string]string{"atomic": "1"})
	if rw.Code != http.StatusOK {
		t.Fatalf("atomic mixed: %d %s", rw.Code, rw.Body.String())
	}
	out = map[string]any{}
	_ = json.Unmarshal(rw.Body.Bytes(), &out)
	if out["atomic"] != true || out["imported"] != float64(0) || out["failed"] != float64(1) {
		t.Fatalf("unexpected atomic mixed result: %+v", out)
	}

	_, afterMixed := c.do("GET", "/admin/api/resources/sales/contacts/records", nil)
	if int(afterMixed["total"].(float64)) != initialTotal {
		t.Fatalf("expected %d records after dryRun+failed atomic, got %v", initialTotal, afterMixed["total"])
	}

	// Atomic import with all valid rows should commit all.
	csvGood := "name,company\nPerson One,Co1\nPerson Two,Co2\n"
	rw = uploadMultipartCSV(t, c, "/admin/api/resources/sales/contacts/import.csv", csvGood, map[string]string{"atomic": "1"})
	if rw.Code != http.StatusOK {
		t.Fatalf("atomic good: %d %s", rw.Code, rw.Body.String())
	}
	out = map[string]any{}
	_ = json.Unmarshal(rw.Body.Bytes(), &out)
	if out["imported"] != float64(2) || out["failed"] != float64(0) {
		t.Fatalf("unexpected atomic good result: %+v", out)
	}
}

func TestR7Batch1_CustomTabs(t *testing.T) {
	c, p := setup(t, true)
	p.AddTabs("sales", "deals",
		panel.NewTab("high_value", "High Value").WhereGe("amount", 10000),
		panel.NewTab("not_won", "Not Won").WhereNot("stage", "won"),
	)
	c.login("admin", "admin@123")

	rec, _ := c.do("GET", "/admin/api/resources/sales/deals/records?tab=high_value", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list tab: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Total int `json:"total"`
		Tabs  []struct {
			Value string `json:"value"`
			Label string `json:"label"`
			Count int    `json:"count"`
		} `json:"tabs"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Tabs) != 3 || out.Tabs[1].Value != "high_value" || out.Tabs[1].Label != "High Value" || out.Tabs[1].Count != out.Total {
		t.Fatalf("unexpected custom tabs: total=%d tabs=%+v", out.Total, out.Tabs)
	}
}

func TestR7Batch1_BulkAndConditionalActions(t *testing.T) {
	c, p := setup(t, true)
	var seenBulkIDs []string
	var seenReadonly any
	p.AddAction(panel.CustomAction{
		Name:       "archive_deals",
		Label:      "Archive",
		Scope:      "bulk",
		AlsoRow:    true,
		Dataset:    "sales",
		Collection: "deals",
		When:       map[string][]string{"stage": {"lead"}},
		FromRecord: true,
		Fields: []schema.ActionField{
			{Name: "reason", Label: "Reason", Required: true},
			{Name: "locked", Label: "Locked", Readonly: true, Default: "server-default"},
		},
		Run: func(ctx context.Context, req panel.ActionRequest) (panel.ActionResult, error) {
			seenBulkIDs = append([]string(nil), req.IDs...)
			seenReadonly = req.Input["locked"]
			return panel.ActionResult{Message: "Archived"}, nil
		},
	})
	var seenTrashID string
	p.AddAction(panel.CustomAction{
		Name:       "inspect_trash",
		Label:      "Inspect Trash",
		Scope:      "bulk",
		Dataset:    "sales",
		Collection: "deals",
		InTrash:    true,
		Run: func(ctx context.Context, req panel.ActionRequest) (panel.ActionResult, error) {
			if len(req.Records) > 0 {
				seenTrashID = req.Records[0].ID
			}
			return panel.ActionResult{Message: "Inspected"}, nil
		},
	})

	c.login("admin", "admin@123")
	create := func(title, stage string) string {
		rw, body := c.do("POST", "/admin/api/resources/sales/deals/records", map[string]any{
			"data": map[string]any{"title": title, "stage": stage, "pipeline": "enterprise", "status": "open", "lastActivityAt": "2026-01-01T00:00:00Z", "amount": 500},
		})
		if rw.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rw.Code, rw.Body.String())
		}
		if rec, ok := body["record"].(map[string]any); ok {
			return rec["id"].(string)
		}
		return body["id"].(string)
	}
	idLead1 := create("L1", "lead")
	idLead2 := create("L2", "lead")
	idWon := create("W1", "won")

	// Bulk action succeeds on matching lead records and strips client-supplied readonly field.
	rw, _ := c.do("POST", "/admin/api/resources/sales/deals/bulk-actions/archive_deals", map[string]any{
		"ids":   []string{idLead1, idLead2},
		"input": map[string]any{"reason": "cleanup", "locked": "tampered"},
	})
	if rw.Code != http.StatusOK {
		t.Fatalf("bulk action: %d %s", rw.Code, rw.Body.String())
	}
	if len(seenBulkIDs) != 2 || seenReadonly != "server-default" {
		t.Fatalf("unexpected bulk result ids=%v readonly=%v", seenBulkIDs, seenReadonly)
	}

	// AlsoRow lets the same bulk action run on a single row, and When rejects non-matching stage.
	rw, _ = c.do("POST", "/admin/api/resources/sales/deals/records/"+idWon+"/actions/archive_deals", map[string]any{
		"input": map[string]any{"reason": "nope"},
	})
	if rw.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for non-matching When, got %d %s", rw.Code, rw.Body.String())
	}

	// Soft-delete idWon and run InTrash bulk action against it.
	rw, _ = c.do("DELETE", "/admin/api/resources/sales/deals/records/"+idWon, nil)
	if rw.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rw.Code, rw.Body.String())
	}
	rw, _ = c.do("POST", "/admin/api/resources/sales/deals/bulk-actions/inspect_trash", map[string]any{
		"ids": []string{idWon},
	})
	if rw.Code != http.StatusOK || seenTrashID != idWon {
		t.Fatalf("inTrash bulk action: code=%d body=%s seen=%q", rw.Code, rw.Body.String(), seenTrashID)
	}
}
