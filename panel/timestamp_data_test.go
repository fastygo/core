package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

func timestampList(t *testing.T, f trendFixture, s meta.Session, ds, col, query string) []Row {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/api/resources/"+ds+"/"+col+"/records?"+query, nil)
	req.SetPathValue("dataset", ds)
	req.SetPathValue("collection", col)
	f.p.handleList(w, req, s)
	if w.Code != http.StatusOK {
		t.Fatalf("list %s/%s?%s: %d %s", ds, col, query, w.Code, w.Body.String())
	}
	var body struct {
		Records []Row ` json:"records" `
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Records
}

func rowIDs(rows []Row) []string {
	ids := []string{}
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestMediaTimestampDataFields(t *testing.T) {
	f := setupTrend(t)
	admin := meta.Session{Username: "admin", Role: "admin"}
	reader := meta.Session{Username: "alice", Role: "reader"}
	if err := f.p.ensureMediaDataset(f.ctx); err != nil {
		t.Fatal(err)
	}
	// The media dataset is hidden from panel resources; expose an identical model
	// as well to exercise the resource handlers.
	if _, err := f.p.svc.CreateDataset(f.ctx, domain.OfflinePrincipal{}, domain.Dataset{ID: "media-view", Name: "media-view", EntityModel: mediaModel}); err != nil {
		t.Fatal(err)
	}
	if err := f.p.meta.PutRole(f.ctx, meta.Role{Name: "reader", Grants: map[string][]string{
		"panel-media/media": {"read"}, "media-view/media": {"read"},
	}}); err != nil {
		t.Fatal(err)
	}
	values := []string{"2020-01-02T00:00:00Z", "2020-01-03T00:00:00Z", "2020-01-01T00:00:00Z"}
	for _, ds := range []string{DefaultMediaDataset, "media-view"} {
		for i, v := range values {
			data := map[string]any{
				"digest": fmt.Sprintf("digest-%d", i), "filename": fmt.Sprintf("file-%d", i),
				"mime": "text/plain", "size": float64(i + 1), "tenant": meta.DefaultTenant,
				"createdAt": v, "updatedAt": v,
			}
			if _, err := f.p.svc.CreateRecord(f.ctx, domain.OfflinePrincipal{}, ds, mediaCollection, fmt.Sprintf("m%d", i), data); err != nil {
				t.Fatal(err)
			}
		}
	}

	cases := []struct {
		name string
		pf   PolicyFilter
		want []string
	}{
		{"eq", FieldEq("createdAt", values[0]), []string{"m0"}},
		{"ne", FieldNeq("createdAt", values[0]), []string{"m1", "m2"}},
		{"or", AnyOf(FieldEq("createdAt", values[0]), FieldEq("updatedAt", values[2])), []string{"m0", "m2"}},
	}
	original := append([]recordPolicyEntry(nil), f.p.recordPolicies...)
	for _, tc := range cases {
		pf := tc.pf
		for _, ds := range []string{DefaultMediaDataset, "media-view"} {
			f.p.recordPolicies = append([]recordPolicyEntry(nil), original...)
			for _, d := range []string{DefaultMediaDataset, "media-view"} {
				f.p.AddRecordPredicate(d, mediaCollection, func(context.Context, meta.Session, string) PolicyFilter { return pf })
			}
			resources, err := schema.Resources(ds, mediaModel)
			if err != nil || len(resources) != 1 {
				t.Fatalf("media schema: %v %v", resources, err)
			}
			res := resources[0]
			if _, _, denied, exact := pf.ToStorageFiltersForResource(res); denied || !exact {
				t.Errorf("%s %s: media policy should be pushed to SQL", ds, tc.name)
			}
			rows, err := f.p.queryAllPushed(f.ctx, reader, res, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := rowIDs(rows); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%s %s: rows %v, want %v", ds, tc.name, got, tc.want)
			}
		}
		if got := rowIDs(timestampList(t, f, reader, "media-view", mediaCollection, "")); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("media list %s: %v, want %v", tc.name, got, tc.want)
		}
		out, err := f.p.agg().Aggregate(f.ctx, f.p, reader, AggregateQuery{Dataset: "media-view", Collection: mediaCollection, Op: "count"})
		if err != nil || out.Count != len(tc.want) {
			t.Errorf("media count %s: %+v err=%v", tc.name, out, err)
		}
	}
	f.p.recordPolicies = original

	filter := "filter.createdAt=" + url.QueryEscape(values[1])
	if got := rowIDs(timestampList(t, f, admin, "media-view", mediaCollection, filter)); !reflect.DeepEqual(got, []string{"m1"}) {
		t.Errorf("media equality filter: %v", got)
	}
	rng := "filter.updatedAt.from=" + url.QueryEscape(values[0]) + "&filter.updatedAt.to=" + url.QueryEscape(values[1])
	if got := rowIDs(timestampList(t, f, admin, "media-view", mediaCollection, rng)); !reflect.DeepEqual(got, []string{"m0", "m1"}) {
		t.Errorf("media range filter: %v", got)
	}
	mediaResources, err := schema.Resources(DefaultMediaDataset, mediaModel)
	if err != nil || len(mediaResources) != 1 {
		t.Fatalf("media schema: %v %v", mediaResources, err)
	}
	for _, field := range []string{"createdAt", "updatedAt"} {
		sq := domain.ListQuery{
			Predicates: []domain.Filter{domain.FilterNe(field, values[2])},
			OrderBy:    []domain.SortField{{Field: field, Desc: true}},
		}
		page, err := f.p.svc.ListRecordsQuery(f.ctx, f.p.Principal(f.ctx, admin), DefaultMediaDataset, mediaCollection, sq)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, rec := range page.Records {
			got = append(got, rec.ID)
		}
		if !reflect.DeepEqual(got, []string{"m1", "m0"}) {
			t.Errorf("media server filter and sort by %s: %v", field, got)
		}
		rows, err := f.p.queryAllServer(f.ctx, admin, mediaResources[0], domain.ListQuery{Filters: []domain.Eq{{Field: field, Value: values[2]}}})
		if err != nil || !reflect.DeepEqual(rowIDs(rows), []string{"m2"}) {
			t.Errorf("media equality filter by %s: %v err=%v", field, rowIDs(rows), err)
		}
	}

	f.spy.reset()
	grouped, err := f.p.agg().Aggregate(f.ctx, f.p, admin, AggregateQuery{Dataset: "media-view", Collection: mediaCollection, Op: "count", GroupBy: "createdAt"})
	if err != nil {
		t.Fatal(err)
	}
	wantGroups := []AggregateBucket{{Key: values[2], Count: 1, Value: 1}, {Key: values[0], Count: 1, Value: 1}, {Key: values[1], Count: 1, Value: 1}}
	if !reflect.DeepEqual(grouped.Buckets, wantGroups) {
		t.Errorf("media grouping: %+v, want %+v", grouped.Buckets, wantGroups)
	}
	if len(f.spy.aggregates) != 1 || f.spy.lists != 0 {
		t.Errorf("media grouping should use SQL: aggregates=%d lists=%d", len(f.spy.aggregates), f.spy.lists)
	}

	trend, err := f.p.agg().Aggregate(f.ctx, f.p, admin, AggregateQuery{Dataset: "media-view", Collection: mediaCollection, Op: "count", TimeField: "createdAt"})
	if err != nil || trend.Count != 3 || len(trend.Buckets) != 1 || trend.Buckets[0].Key == "2020-01-01" {
		t.Errorf("media trend should use system creation time: %+v err=%v", trend, err)
	}

	w := httptest.NewRecorder()
	f.p.serveWidget(w, httptest.NewRequest(http.MethodGet, "/", nil), admin, Widget{ID: "table", Type: "table", Resource: "media-view/media", Limit: 10})
	if w.Code != http.StatusOK {
		t.Fatalf("media table: %d %s", w.Code, w.Body.String())
	}
	var table struct {
		Rows []Row ` json:"rows" `
	}
	if err := json.Unmarshal(w.Body.Bytes(), &table); err != nil {
		t.Fatal(err)
	}
	if got := rowIDs(table.Rows); !reflect.DeepEqual(got, []string{"m1", "m0", "m2"}) {
		t.Errorf("media table should sort by data updatedAt: %v", got)
	}
}

func TestTimestampQueriesWithoutTimestampDataFields(t *testing.T) {
	f := setupTrend(t)
	admin := meta.Session{Username: "admin", Role: "admin"}
	reader := meta.Session{Username: "alice", Role: "reader"}

	for _, query := range []string{
		"",
		"filter.createdAt=2026-12-28T00:00:00Z",
		"filter.createdAt.from=2026-12-01T00:00:00Z",
		"filter.updatedAt.in=2026-12-28T00:00:00Z",
		"sort=createdAt",
		"sort=-updatedAt",
	} {
		timestampList(t, f, admin, "trends", "plain", query)
	}

	for _, field := range []string{"createdAt", "updatedAt"} {
		f.spy.reset()
		grouped := f.aggregate(t, admin, AggregateQuery{Collection: "plain", Op: "count", GroupBy: field})
		if f.spy.lists == 0 || len(f.spy.aggregates) != 0 {
			t.Errorf("grouping by undeclared %s should stream: %+v", field, grouped)
		}
	}

	w := httptest.NewRecorder()
	f.p.serveWidget(w, httptest.NewRequest(http.MethodGet, "/", nil), admin, Widget{ID: "table", Type: "table", Resource: "trends/plain", Limit: 10})
	if w.Code != http.StatusOK {
		t.Fatalf("table widget: %d %s", w.Code, w.Body.String())
	}

	f.spy.reset()
	trend := f.aggregate(t, admin, AggregateQuery{Collection: "plain", Op: "count", TimeField: "createdAt", Interval: "month"})
	if trend.Count != 5 || f.spy.lists != 0 || len(f.spy.aggregates) != 1 {
		t.Fatalf("trend without timestamp data field: %+v aggregates=%d lists=%d", trend, len(f.spy.aggregates), f.spy.lists)
	}
	for _, eq := range f.spy.aggregates[0].Groups {
		if eq.Field != domain.SystemFieldCreatedAt {
			t.Errorf("trend group field = %q, want %q", eq.Field, domain.SystemFieldCreatedAt)
		}
	}

	// A policy on an undeclared data field is evaluated in Go, matching no records.
	f.p.AddRecordPredicate("trends", "plain", func(context.Context, meta.Session, string) PolicyFilter {
		return AnyOf(FieldEq("createdAt", "2026-12-28T00:00:00Z"), FieldEq("owner", "bob"))
	})
	if got := rowIDs(timestampList(t, f, reader, "trends", "plain", "")); !reflect.DeepEqual(got, []string{"plain-2"}) {
		t.Errorf("undeclared policy field: %v", got)
	}
	if got := f.aggregate(t, reader, AggregateQuery{Collection: "plain", Op: "count", TimeField: "createdAt"}); got.Count != 1 {
		t.Errorf("trend with undeclared policy field: %+v", got)
	}
}
