package panel_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

type spyStoreAggregator struct {
	aggCalls   atomic.Int32
	tableCalls atomic.Int32
	lastSpec   panel.StoreAggregateSpec
	lastTable  panel.StoreTableQuery
	aggResult  panel.StoreAggregateResult
	tableRows  []domain.Record
}

func (s *spyStoreAggregator) Aggregate(_ context.Context, _, _ string, spec panel.StoreAggregateSpec) (panel.StoreAggregateResult, error) {
	s.aggCalls.Add(1)
	s.lastSpec = spec
	return s.aggResult, nil
}

func (s *spyStoreAggregator) QueryTable(_ context.Context, _, _ string, q panel.StoreTableQuery) ([]domain.Record, error) {
	s.tableCalls.Add(1)
	s.lastTable = q
	return s.tableRows, nil
}

func TestDeclarativeRecordPredicatePushdownAndFallback(t *testing.T) {
	c, p := setup(t, true)
	ctx := context.Background()
	c.login("admin", "admin@123")

	deals := []struct {
		id     string
		title  string
		owner  string
		stage  string
		amount int
	}{
		{"d-a1", "Alpha One", "viewer", "new", 100},
		{"d-a2", "Alpha Two", "viewer", "won", 400},
		{"d-b1", "Beta One", "other", "new", 900},
		{"d-b2", "Beta Two", "other", "won", 1600},
	}
	for _, d := range deals {
		rec, _ := c.do(http.MethodPost, "/admin/api/resources/sales/deals/records", map[string]any{
			"id": d.id,
			"data": map[string]any{
				"title":          d.title,
				"contactId":          d.owner,
				"amount":         d.amount,
				"currency":       "USD",
				"pipeline":       "default",
				"stage":          d.stage,
				"status":         "open",
				"lastActivityAt": "2027-01-01T12:00:00Z",
			},
		})
		if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
			t.Fatalf("seed %s: status=%d body=%s", d.id, rec.Code, rec.Body.String())
		}
	}

	p.AddDashboard(panel.Dashboard{
		ID:    "pred-dash",
		Title: "Predicate Dash",
		Widgets: []panel.Widget{
			{ID: "w-count", Title: "Deals", Type: "stat", Resource: "sales/deals", Query: panel.AggregateQuery{Op: "count"}},
			{ID: "w-table", Title: "Recent", Type: "table", Resource: "sales/deals", Limit: 10},
		},
	})

	// Register declarative predicate: owner == current user (viewer).
	p.AddRecordPredicate("sales", "deals", panel.PolicyFieldEqualsUser("contactId"))

	if w, _ := c.do(http.MethodPost, "/admin/api/plugins/impersonate", map[string]any{"username": "viewer"}); w.Code != http.StatusOK {
		t.Fatalf("impersonate viewer: %d %s", w.Code, w.Body.String())
	}

	viewerSession := meta.Session{
		Username: "viewer",
		Role:     "viewer",
	}

	// 1. Verify ResolveRecordPolicy reports pushable=true and exact storage WHERE filter.
	res, err := p.Resource(ctx, "sales", "deals")
	if err != nil {
		t.Fatalf("Resource: %v", err)
	}
	pf, pushable := p.ResolveRecordPolicy(ctx, viewerSession, res, "read")
	if !pushable {
		t.Fatalf("expected pushable=true for declarative predicate")
	}
	eqs, _, denied, exact := pf.ToStorageFilters()
	if denied || !exact || len(eqs) != 1 || eqs[0].Field != "contactId" || eqs[0].Value != "viewer" {
		t.Fatalf("unexpected storage filters: eqs=%+v denied=%v exact=%v", eqs, denied, exact)
	}

	// 2. Without StoreAggregator, default scanAggregator + list + aggregate return exact 2 allowed rows.
	listRec, _ := c.do(http.MethodGet, "/admin/api/resources/sales/deals/records", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", listRec.Code, listRec.Body.String())
	}
	var listBody struct {
		Total   int         `json:"total"`
		Records []panel.Row `json:"records"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listBody); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if listBody.Total != 2 || len(listBody.Records) != 2 {
		t.Fatalf("expected 2 allowed deals in list, got total=%d len=%d", listBody.Total, len(listBody.Records))
	}

	aggRec, _ := c.do(http.MethodGet, "/admin/api/resources/sales/deals/aggregate?op=min&field=amount&groupBy=currency", nil)
	if aggRec.Code != http.StatusOK {
		t.Fatalf("aggregate min: %d %s", aggRec.Code, aggRec.Body.String())
	}
	var aggBody panel.AggregateResult
	if err := json.Unmarshal(aggRec.Body.Bytes(), &aggBody); err != nil {
		t.Fatalf("decode agg: %v", err)
	}
	if aggBody.Count != 2 || aggBody.Value != 100 {
		t.Fatalf("expected min=100 count=2 for viewer, got %+v", aggBody)
	}

	// 3. With a StoreAggregator configured, pushable+exact declarative predicate routes to SQL with pushed WHERE owner=viewer.
	spy := &spyStoreAggregator{
		aggResult: panel.StoreAggregateResult{Count: 2, Value: 2},
		tableRows: []domain.Record{{ID: "d-a2", Data: map[string]any{"title": "Alpha Two", "contactId": "viewer"}}},
	}
	p.SetStoreAggregator(spy)

	statRec, _ := c.do(http.MethodGet, "/admin/api/dashboards/pred-dash/widgets/w-count", nil)
	if statRec.Code != http.StatusOK {
		t.Fatalf("stat widget with store aggregator: %d %s", statRec.Code, statRec.Body.String())
	}
	tableRec, _ := c.do(http.MethodGet, "/admin/api/dashboards/pred-dash/widgets/w-table", nil)
	if tableRec.Code != http.StatusOK {
		t.Fatalf("table widget with store aggregator: %d %s", tableRec.Code, tableRec.Body.String())
	}
	if spy.aggCalls.Load() != 1 || spy.tableCalls.Load() != 1 {
		t.Fatalf("expected StoreAggregator & StoreTableQuerier to be called once each, got agg=%d table=%d",
			spy.aggCalls.Load(), spy.tableCalls.Load())
	}
	hasOwnerInSpec := false
	for _, eq := range spy.lastSpec.Filters {
		if eq.Field == "contactId" && eq.Value == "viewer" {
			hasOwnerInSpec = true
		}
	}
	for _, pr := range spy.lastSpec.Predicates {
		if pr.Field == "contactId" && pr.Op == "in" {
			for _, v := range pr.Values {
				if v == "viewer" {
					hasOwnerInSpec = true
				}
			}
		}
	}
	if !hasOwnerInSpec {
		t.Fatalf("expected pushed owner filter in SQL aggregate spec, got filters=%+v preds=%+v", spy.lastSpec.Filters, spy.lastSpec.Predicates)
	}
	hasOwnerInTable := false
	for _, eq := range spy.lastTable.Filters {
		if eq.Field == "contactId" && eq.Value == "viewer" {
			hasOwnerInTable = true
		}
	}
	for _, pr := range spy.lastTable.Predicates {
		if pr.Field == "contactId" && pr.Op == "in" {
			for _, v := range pr.Values {
				if v == "viewer" {
					hasOwnerInTable = true
				}
			}
		}
	}
	if !hasOwnerInTable || spy.lastTable.Limit != 10 || spy.lastTable.OrderBy != "updatedAt" || !spy.lastTable.Desc {
		t.Fatalf("unexpected SQL table query spec: %+v", spy.lastTable)
	}

	// 4. Also register an arbitrary Go-func AddRecordPolicy (non-pushable) restricting to stage == "won".
	// StoreAggregator MUST NOT be called (pushable=false); core MUST fall back to exact in-Go filtering.
	p.AddRecordPolicy("sales", "deals", func(_ context.Context, s meta.Session, _ string, rec panel.Row) bool {
		if s.Role == "admin" {
			return true
		}
		stage, _ := rec.Data["stage"].(string)
		return strings.EqualFold(stage, "won")
	})

	_, pushableAfter := p.ResolveRecordPolicy(ctx, viewerSession, res, "read")
	if pushableAfter {
		t.Fatalf("expected pushable=false when arbitrary Go-func RecordPolicy is registered")
	}

	spy.aggCalls.Store(0)
	spy.tableCalls.Store(0)

	statRec2, _ := c.do(http.MethodGet, "/admin/api/dashboards/pred-dash/widgets/w-count", nil)
	if statRec2.Code != http.StatusOK {
		t.Fatalf("stat widget with non-pushable policy: %d %s", statRec2.Code, statRec2.Body.String())
	}
	var statBody struct {
		Result panel.AggregateResult `json:"result"`
	}
	if err := json.Unmarshal(statRec2.Body.Bytes(), &statBody); err != nil {
		t.Fatalf("decode stat2: %v", err)
	}
	tableRec2, _ := c.do(http.MethodGet, "/admin/api/dashboards/pred-dash/widgets/w-table", nil)
	if tableRec2.Code != http.StatusOK {
		t.Fatalf("table widget with non-pushable policy: %d %s", tableRec2.Code, tableRec2.Body.String())
	}
	if spy.aggCalls.Load() != 0 || spy.tableCalls.Load() != 0 {
		t.Fatalf("non-pushable Go-func policy MUST bypass StoreAggregator and fall back to exact in-Go filtering; got agg=%d table=%d",
			spy.aggCalls.Load(), spy.tableCalls.Load())
	}
	if statBody.Result.Count != 1 {
		t.Fatalf("expected exact in-Go count=1 (viewer AND stage=won), got %d", statBody.Result.Count)
	}
	var tableBody struct {
		Rows []panel.Row `json:"rows"`
	}
	if err := json.Unmarshal(tableRec2.Body.Bytes(), &tableBody); err != nil {
		t.Fatalf("decode table2: %v", err)
	}
	if len(tableBody.Rows) != 1 || tableBody.Rows[0].ID != "d-a2" {
		t.Fatalf("expected exact in-Go table row [d-a2], got %+v", tableBody.Rows)
	}
}

func TestPolicyFilterCombinators(t *testing.T) {
	row := panel.Row{Data: map[string]any{"owner": "alice", "group": "north", "internal": false}}
	internalRow := panel.Row{Data: map[string]any{"owner": "alice", "group": "north", "internal": true}}

	f := panel.AllOf(
		panel.FieldEq("owner", "alice"),
		panel.FieldNeq("internal", "true"),
	)
	if !f.Matches(row) || f.Matches(internalRow) {
		t.Fatalf("AllOf(Eq, Neq) mismatch")
	}
	eqs, _, denied, exact := f.ToStorageFilters()
	if denied || exact || len(eqs) != 1 || eqs[0].Field != "owner" {
		t.Fatalf("expected partial pushdown (eq pushed, exact=false), got eqs=%+v denied=%v exact=%v", eqs, denied, exact)
	}

	orF := panel.AnyOf(panel.FieldEq("group", "north"), panel.FieldEq("assignee", "bob"))
	if !orF.Matches(row) {
		t.Fatalf("AnyOf should match group=north")
	}
	_, _, deniedOr, exactOr := orF.ToStorageFilters()
	if deniedOr || exactOr {
		t.Fatalf("AnyOf should not be marked exact for simple ListQuery")
	}

	_, _, deniedEmpty, _ := panel.FieldIn("group").ToStorageFilters()
	if !deniedEmpty {
		t.Fatalf("empty FieldIn must deny all")
	}
}
