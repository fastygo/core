package panel_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
	"github.com/fastygo/core/schema"
)

type spyTableAggregator struct {
	called bool
	rows   []panel.Row
}

func (s *spyTableAggregator) Aggregate(_ context.Context, _ *panel.Panel, _ meta.Session, q panel.AggregateQuery) (panel.AggregateResult, error) {
	return panel.AggregateResult{Op: q.Op, Count: len(s.rows), Value: float64(len(s.rows))}, nil
}

func (s *spyTableAggregator) QueryTable(_ context.Context, _ *panel.Panel, _ meta.Session, _ schema.Resource, limit int) ([]panel.Row, error) {
	s.called = true
	if limit > 0 && len(s.rows) > limit {
		return s.rows[:limit], nil
	}
	return s.rows, nil
}

func TestRecordPolicyEnforcedInSearchTableWidgetAndAggregates(t *testing.T) {
	c, p := setup(t, true)
	c.login("admin", "admin@123")

	// Register a dashboard with stat, chart, trend, and table widgets on sales/deals.
	p.AddDashboard(panel.Dashboard{
		ID:    "sec-dash",
		Title: "Security Dashboard",
		Widgets: []panel.Widget{
			{ID: "deals-count", Title: "Deals", Type: "stat", Resource: "sales/deals", Query: panel.AggregateQuery{Op: "count"}},
			{ID: "deals-sum", Title: "Amount", Type: "chart", Resource: "sales/deals", Query: panel.AggregateQuery{Op: "sum", Field: "amount", GroupBy: "currency"}},
			{ID: "deals-by-stage", Title: "By stage", Type: "chart", Resource: "sales/deals", Query: panel.AggregateQuery{Op: "count", GroupBy: "stage"}},
			{ID: "deals-trend", Title: "Trend", Type: "trend", Resource: "sales/deals", Query: panel.AggregateQuery{Op: "count", TimeField: "createdAt", Interval: "day"}},
			{ID: "deals-recent", Title: "Recent", Type: "table", Resource: "sales/deals", Columns: []string{"title", "amount"}, Limit: 10},
		},
	})

	// Seed 2 deals visible to viewer ("Allowed ...") and 2 forbidden deals ("Secret ...").
	for _, d := range []struct {
		id, title string
		amount    int
	}{
		{"sec-1", "Allowed Alpha Deal", 100},
		{"sec-2", "Allowed Beta Deal", 250},
		{"sec-3", "Secret Gamma Deal", 9000},
		{"sec-4", "Secret Delta Deal", 5000},
	} {
		w, _ := c.do("POST", "/admin/api/resources/sales/deals/records", map[string]any{
			"id":   d.id,
			"data": map[string]any{"title": d.title, "amount": d.amount, "currency": "USD", "pipeline": "default", "stage": "new", "status": "open", "lastActivityAt": "2027-01-01T12:00:00Z"},
		})
		if w.Code != http.StatusCreated && w.Code != http.StatusOK {
			t.Fatalf("seed deal %s: %d %s", d.id, w.Code, w.Body.String())
		}
	}

	// Restrict non-admin sessions to only deals whose title starts with "Allowed".
	p.AddRecordPolicy("sales", "deals", func(_ context.Context, s meta.Session, _ string, rec panel.Row) bool {
		if s.Role == "admin" {
			return true
		}
		title, _ := rec.Data["title"].(string)
		return strings.HasPrefix(title, "Allowed")
	})

	// Impersonate viewer.
	if w, _ := c.do("POST", "/admin/api/plugins/impersonate", map[string]any{"username": "viewer"}); w.Code != http.StatusOK {
		t.Fatalf("impersonate viewer: %d %s", w.Code, w.Body.String())
	}

	// 1. Global search must NOT leak Secret deals and MUST find Allowed deals.
	wSearchSecret, _ := c.do("GET", "/admin/api/search?q=Secret", nil)
	if wSearchSecret.Code != http.StatusOK {
		t.Fatalf("search Secret: %d %s", wSearchSecret.Code, wSearchSecret.Body.String())
	}
	if strings.Contains(wSearchSecret.Body.String(), "Secret Gamma") || strings.Contains(wSearchSecret.Body.String(), "Secret Delta") {
		t.Fatalf("global /api/search leaked forbidden records: %s", wSearchSecret.Body.String())
	}
	wSearchAllowed, _ := c.do("GET", "/admin/api/search?q=Allowed", nil)
	if wSearchAllowed.Code != http.StatusOK || !strings.Contains(wSearchAllowed.Body.String(), "Allowed Alpha") {
		t.Fatalf("global /api/search missed allowed record: %d %s", wSearchAllowed.Code, wSearchAllowed.Body.String())
	}

	// 2. Dashboard table widget must return ONLY the 2 Allowed deals.
	wTable, _ := c.do("GET", "/admin/api/dashboards/sec-dash/widgets/deals-recent", nil)
	if wTable.Code != http.StatusOK {
		t.Fatalf("table widget: %d %s", wTable.Code, wTable.Body.String())
	}
	var tableResp struct {
		Rows []panel.Row `json:"rows"`
	}
	_ = json.Unmarshal(wTable.Body.Bytes(), &tableResp)
	if len(tableResp.Rows) != 2 {
		t.Fatalf("table widget expected 2 allowed rows, got %d: %s", len(tableResp.Rows), wTable.Body.String())
	}
	if strings.Contains(wTable.Body.String(), "Secret") {
		t.Fatalf("table widget leaked forbidden records: %s", wTable.Body.String())
	}

	// 3. Stat, chart, and trend aggregates must match ONLY the 2 allowed rows (count=2, sum=350).
	checkCount := func(wid string, wantCount int, wantSum float64) {
		t.Helper()
		w, _ := c.do("GET", "/admin/api/dashboards/sec-dash/widgets/"+wid, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("widget %s: %d %s", wid, w.Code, w.Body.String())
		}
		var out struct {
			Result panel.AggregateResult `json:"result"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if out.Result.Count != wantCount {
			t.Fatalf("widget %s: want count=%d, got %d (body=%s)", wid, wantCount, out.Result.Count, w.Body.String())
		}
		if wantSum > 0 && out.Result.Value != wantSum {
			t.Fatalf("widget %s: want value=%v, got %v (body=%s)", wid, wantSum, out.Result.Value, w.Body.String())
		}
	}
	checkCount("deals-count", 2, 0)
	checkCount("deals-sum", 2, 350)
	checkCount("deals-by-stage", 2, 0)
	checkCount("deals-trend", 2, 0)

	// 4. Table widgets respect SetAggregator (TableAggregator) AND still enforce RecordPolicy defense-in-depth.
	spy := &spyTableAggregator{
		rows: []panel.Row{
			{ID: "sec-1", Data: map[string]any{"title": "Allowed Alpha Deal", "amount": 100}},
			{ID: "sec-3", Data: map[string]any{"title": "Secret Gamma Deal", "amount": 9000}},
		},
	}
	p.SetAggregator(spy)
	wCustomTable, _ := c.do("GET", "/admin/api/dashboards/sec-dash/widgets/deals-recent", nil)
	if wCustomTable.Code != http.StatusOK {
		t.Fatalf("custom table widget: %d %s", wCustomTable.Code, wCustomTable.Body.String())
	}
	if !spy.called {
		t.Fatal("expected table widget to invoke TableAggregator registered via SetAggregator")
	}
	if strings.Contains(wCustomTable.Body.String(), "Secret Gamma") {
		t.Fatalf("table widget with custom TableAggregator leaked forbidden row: %s", wCustomTable.Body.String())
	}
}
