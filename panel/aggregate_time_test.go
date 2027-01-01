package panel

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/ports"
	"github.com/fastygo/server/pkg/service"
	"github.com/fastygo/server/pkg/store/factory"

	"github.com/fastygo/core/meta"
)

type trendSpyStore struct {
	ports.Store
	ports.RecordLister
	mu         sync.Mutex
	aggregates []domain.AggregateSpec
	lists      int
	failAgg    bool
}

func (s *trendSpyStore) Aggregate(ctx context.Context, ds, col string, spec domain.AggregateSpec) (domain.AggregateResult, error) {
	s.mu.Lock()
	s.aggregates = append(s.aggregates, spec)
	fail := s.failAgg
	s.mu.Unlock()
	if fail {
		return domain.AggregateResult{}, fmt.Errorf("aggregation unavailable")
	}
	return s.Store.(ports.RecordAggregator).Aggregate(ctx, ds, col, spec)
}

func (s *trendSpyStore) ListRecordsQuery(ctx context.Context, ds, col string, q domain.ListQuery) (domain.Page, error) {
	s.mu.Lock()
	s.lists++
	s.mu.Unlock()
	return s.RecordLister.ListRecordsQuery(ctx, ds, col, q)
}

func (s *trendSpyStore) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aggregates = nil
	s.lists = 0
}

type trendFixture struct {
	p   *Panel
	spy *trendSpyStore
	ctx context.Context
}

func setupTrend(t *testing.T) trendFixture {
	t.Helper()
	ctx := context.Background()
	pg := testPostgresDSN(t)
	driver, dsn := "sqlite", filepath.Join(t.TempDir(), "trend.db")
	open := "sqlite://" + dsn
	if pg != "" {
		driver, dsn, open = "pgx", pg, pg
	}
	st, err := factory.Open(ctx, open)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	spy := &trendSpyStore{Store: st, RecordLister: st.(ports.RecordLister)}
	svc := service.NewCoreService(spy, spy, spy, spy, spy)
	admin := domain.OfflinePrincipal{}
	model := json.RawMessage(`{
  "$schema": "urn:smarty-cab:entity:3",
  "version": 3,
  "name": "trends",
  "collections": [
    {"name": "events", "fields": [
      {"name": "owner", "type": "string"},
      {"name": "amount", "type": "integer"},
      {"name": "occurredAt", "type": "string"},
      {"name": "updatedAt", "type": "string"},
      {"name": "createdAt", "type": "string"}
    ]},
    {"name": "plain", "fields": [
      {"name": "owner", "type": "string"},
      {"name": "amount", "type": "integer"},
      {"name": "occurredAt", "type": "string"}
    ]}
  ]
}`)
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "trends", Name: "trends", EntityModel: model}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	times := []string{
		"2026-12-27T23:59:59.5Z", // Sunday
		"2026-12-28T00:00:00Z",   // Monday
		"2027-01-01T00:00:00Z",
		"2027-01-03T23:00:00.25Z",
		"2027-01-04T00:00:00Z",
	}
	owners := []string{"alice", "alice", "bob", "alice", "carol"}
	for _, col := range []string{"events", "plain"} {
		for i, ts := range times {
			id := fmt.Sprintf("%s-%d", col, i)
			data := map[string]any{"owner": owners[i], "amount": float64((i + 1) * 10), "occurredAt": "2020-01-02"}
			if col == "events" {
				data["createdAt"] = fmt.Sprintf("2020-02-0%dT00:00:00Z", i+1)
				data["updatedAt"] = fmt.Sprintf("2020-03-0%dT00:00:00Z", i+1)
			}
			if _, err := svc.CreateRecord(ctx, admin, "trends", col, id, data); err != nil {
				t.Fatal(err)
			}
			q := "UPDATE fastygo_records SET created_at = ?, updated_at = ? WHERE id = ?"
			if pg != "" {
				q = "UPDATE fastygo_records SET created_at = $1, updated_at = $2 WHERE id = $3"
			}
			if _, err := db.Exec(q, ts, ts, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	p, _ := newInternalTestPanel(t, svc, openMeta(t, ":memory:"), Config{Dev: true})
	if err := p.meta.PutRole(ctx, meta.Role{Name: "reader", Grants: map[string][]string{
		"trends/events": {"read"}, "trends/plain": {"read"},
	}}); err != nil {
		t.Fatal(err)
	}
	spy.reset()
	return trendFixture{p: p, spy: spy, ctx: ctx}
}

func (f trendFixture) aggregate(t *testing.T, s meta.Session, q AggregateQuery) AggregateResult {
	t.Helper()
	q.Dataset = "trends"
	if q.Collection == "" {
		q.Collection = "plain"
	}
	out, err := f.p.agg().Aggregate(f.ctx, f.p, s, q)
	if err != nil {
		t.Fatalf("aggregate %+v: %v", q, err)
	}
	return out
}

func TestTimeTrendUsesSQLBuckets(t *testing.T) {
	f := setupTrend(t)
	admin := meta.Session{Username: "admin", Role: "admin"}
	days := []AggregateBucket{{"2026-12-27", 1, 1}, {"2026-12-28", 1, 1}, {"2027-01-01", 1, 1}, {"2027-01-03", 1, 1}, {"2027-01-04", 1, 1}}
	tests := []struct {
		interval string
		bucket   string
		want     []AggregateBucket
	}{
		{"", "day", days},
		{"day", "day", days},
		{"unknown", "day", days},
		{"week", "week", []AggregateBucket{{"2026-W52", 1, 1}, {"2026-W53", 3, 3}, {"2027-W01", 1, 1}}},
		{"month", "month", []AggregateBucket{{"2026-12", 2, 2}, {"2027-01", 3, 3}}},
	}
	for _, tc := range tests {
		f.spy.reset()
		got := f.aggregate(t, admin, AggregateQuery{Op: "count", TimeField: "createdAt", Interval: tc.interval})
		if !reflect.DeepEqual(got.Buckets, tc.want) || got.Count != 5 {
			t.Errorf("interval %q: got %+v, want buckets %+v", tc.interval, got, tc.want)
		}
		if f.spy.lists != 0 || len(f.spy.aggregates) != 1 {
			t.Fatalf("interval %q: expected one SQL aggregate and no streaming, got %d aggregates and %d lists", tc.interval, len(f.spy.aggregates), f.spy.lists)
		}
		wantGroup := []domain.AggregateGroup{{Field: domain.SystemFieldCreatedAt, Bucket: tc.bucket, Alias: "bucket"}}
		if g := f.spy.aggregates[0].Groups; !reflect.DeepEqual(g, wantGroup) {
			t.Errorf("interval %q: groups %+v, want %+v", tc.interval, g, wantGroup)
		}
	}
}

func TestTimeTrendSQLMatchesStreaming(t *testing.T) {
	f := setupTrend(t)
	admin := meta.Session{Username: "admin", Role: "admin"}
	reader := meta.Session{Username: "alice", Role: "reader"}
	f.p.AddRecordPredicate("trends", "plain", func(context.Context, meta.Session, string) PolicyFilter {
		return AnyOf(FieldEq("owner", "alice"), FieldEq("owner", "carol"))
	})
	queries := []AggregateQuery{
		{Op: "count", Interval: "week"},
		{Op: "sum", Field: "amount", Interval: "month"},
		{Op: "avg", Field: "amount", Interval: "month"},
		{Op: "min", Field: "amount", Interval: "month"},
		{Op: "max", Field: "amount", Interval: "month"},
		{Op: "count", Interval: "day", Filters: map[string]string{"owner": "alice"}},
		{Op: "sum", Field: "amount", Interval: "week", MinGroupSize: 2},
		{Op: "count", Interval: "week", MinGroupSize: 2, GroupLimit: 1},
		{Op: "count", Interval: "day", GroupLimit: 2},
		{Op: "count", Interval: "day", GroupBy: "owner", GroupLimit: 3},
		{Op: "count", Interval: "day", Filters: map[string]string{"owner": "nobody"}},
		{Collection: "events", Op: "count", Interval: "month"},
	}
	for i, q := range queries {
		q.TimeField = "createdAt"
		for _, s := range []meta.Session{admin, reader} {
			f.spy.reset()
			f.spy.failAgg = false
			got := f.aggregate(t, s, q)
			if f.spy.lists != 0 || len(f.spy.aggregates) != 1 {
				t.Fatalf("query %d role %s: expected SQL aggregation, got %d aggregates and %d lists", i, s.Role, len(f.spy.aggregates), f.spy.lists)
			}
			f.spy.failAgg = true
			want := f.aggregate(t, s, q)
			f.spy.failAgg = false
			if !reflect.DeepEqual(got, want) {
				t.Errorf("query %d role %s: SQL %+v, streaming %+v", i, s.Role, got, want)
			}
		}
	}
	got := f.aggregate(t, reader, AggregateQuery{TimeField: "createdAt", Interval: "month"})
	if got.Count != 4 {
		t.Errorf("restricted reader count = %d, want 4", got.Count)
	}
}

func TestTimeTrendStreamingFallbacks(t *testing.T) {
	f := setupTrend(t)
	admin := meta.Session{Username: "admin", Role: "admin"}
	reader := meta.Session{Username: "alice", Role: "reader"}

	for _, tc := range []struct{ field, col, want string }{
		{"occurredAt", "plain", "2020-01-02"},
		{"updatedAt", "events", "2020-03-01"},
	} {
		f.spy.reset()
		got := f.aggregate(t, admin, AggregateQuery{Collection: tc.col, TimeField: tc.field, Interval: "day"})
		if got.Count != 5 || f.spy.lists == 0 || len(f.spy.aggregates) != 0 {
			t.Errorf("%s: expected streaming fallback, got %+v aggregates=%d lists=%d", tc.field, got, len(f.spy.aggregates), f.spy.lists)
		}
		if len(got.Buckets) == 0 || got.Buckets[0].Key != tc.want {
			t.Errorf("%s: unexpected buckets %+v", tc.field, got.Buckets)
		}
	}

	f.p.AddRecordPredicate("trends", "plain", func(context.Context, meta.Session, string) PolicyFilter {
		return DenyAll()
	})
	f.spy.reset()
	if got := f.aggregate(t, reader, AggregateQuery{TimeField: "createdAt"}); got.Count != 0 || len(got.Buckets) != 0 {
		t.Errorf("deny all: %+v", got)
	}

	f.p.AddRecordPredicate("trends", "events", PolicyFieldEqualsUser("owner"))
	f.p.AddRecordPolicy("trends", "events", func(_ context.Context, _ meta.Session, _ string, r Row) bool {
		v, _ := num(r.Data["amount"])
		return v >= 20
	})
	f.spy.reset()
	got := f.aggregate(t, reader, AggregateQuery{Collection: "events", TimeField: "createdAt", Interval: "month"})
	if got.Count != 2 {
		t.Errorf("Go-func policy: %+v, want count 2", got)
	}
	if len(f.spy.aggregates) != 0 || f.spy.lists == 0 {
		t.Errorf("Go-func policy must stream: aggregates=%d lists=%d", len(f.spy.aggregates), f.spy.lists)
	}
}

func TestShadowedTimestampDataFieldsKeepDataSemantics(t *testing.T) {
	admin := meta.Session{Username: "admin", Role: "admin"}
	reader := meta.Session{Username: "alice", Role: "reader"}
	first := "2020-02-01T00:00:00Z"
	second := "2020-02-02T00:00:00Z"

	policies := []struct {
		name  string
		pf    PolicyFilter
		want  int
		first string
	}{
		{"eq", FieldEq("createdAt", first), 1, "events-0"},
		{"in", FieldIn("createdAt", first, second), 2, "events-1"},
		{"neq", FieldNeq("createdAt", first), 4, "events-4"},
		{"or", AnyOf(FieldEq("createdAt", first), FieldEq("owner", "bob")), 2, "events-2"},
		{"and", AllOf(FieldEq("owner", "alice"), FieldNeq("createdAt", first)), 2, "events-3"},
	}
	for _, tc := range policies {
		t.Run(tc.name, func(t *testing.T) {
			f := setupTrend(t)
			f.p.AddRecordPredicate("trends", "events", func(context.Context, meta.Session, string) PolicyFilter { return tc.pf })
			res, err := f.p.Resource(f.ctx, "trends", "events")
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range []AggregateQuery{
				{Collection: "events", Op: "count"},
				{Collection: "events", Op: "count", GroupBy: "owner"},
				{Collection: "events", Op: "count", TimeField: "createdAt", Interval: "month"},
			} {
				if got := f.aggregate(t, reader, q); got.Count != tc.want {
					t.Errorf("aggregate %+v: count=%d, want %d", q, got.Count, tc.want)
				}
			}
			rows, err := f.p.queryAllPushed(f.ctx, reader, res, nil)
			if err != nil || len(rows) != tc.want {
				t.Errorf("rows=%d err=%v, want %d", len(rows), err, tc.want)
			}
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/admin/api/dashboards/d/widgets/table", nil)
			f.p.serveWidget(w, req, reader, Widget{ID: "table", Type: "table", Resource: "trends/events", Limit: 10})
			if w.Code != http.StatusOK {
				t.Fatalf("table widget: %d %s", w.Code, w.Body.String())
			}
			var table struct {
				Rows []Row ` json:"rows" `
			}
			if err := json.Unmarshal(w.Body.Bytes(), &table); err != nil {
				t.Fatal(err)
			}
			if len(table.Rows) != tc.want {
				t.Errorf("table rows=%d, want %d", len(table.Rows), tc.want)
			}
			if len(table.Rows) > 0 && table.Rows[0].ID != tc.first {
				t.Errorf("table should sort by data updatedAt, got first row %s", table.Rows[0].ID)
			}
		})
	}

	f := setupTrend(t)
	grouped := f.aggregate(t, admin, AggregateQuery{Collection: "events", GroupBy: "createdAt", Op: "count"})
	if len(grouped.Buckets) != 5 || grouped.Buckets[0].Key != first {
		t.Errorf("group by data createdAt: %+v", grouped)
	}
	filtered := f.aggregate(t, admin, AggregateQuery{Collection: "events", Filters: map[string]string{"createdAt": first}})
	if filtered.Count != 1 {
		t.Errorf("filter data createdAt: %+v", filtered)
	}
	trend := f.aggregate(t, admin, AggregateQuery{Collection: "events", TimeField: "createdAt", Interval: "day"})
	if len(trend.Buckets) == 0 || trend.Buckets[0].Key != "2026-12-27" {
		t.Errorf("createdAt trend must use system time: %+v", trend)
	}

	for _, query := range []string{
		"filter.createdAt.from=2020-02-02T00:00:00Z&filter.createdAt.to=2020-02-03T00:00:00Z",
		"filter.updatedAt.in=2020-03-02T00:00:00Z,2020-03-03T00:00:00Z",
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/admin/api/resources/trends/events/records?"+query, nil)
		req.SetPathValue("dataset", "trends")
		req.SetPathValue("collection", "events")
		f.p.handleList(w, req, admin)
		if w.Code != http.StatusOK {
			t.Fatalf("list %s: %d %s", query, w.Code, w.Body.String())
		}
		var body struct {
			Records []Row ` json:"records" `
			Total   int   ` json:"total" `
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Records) != 2 || body.Total != 2 {
			t.Errorf("list %s: %s", query, strings.TrimSpace(w.Body.String()))
		}
	}
}
