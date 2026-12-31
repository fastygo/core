package panel_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

func setupServerQueryPanel(t *testing.T) (*client, *panel.Panel) {
	t.Helper()
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	model := json.RawMessage(`{
		"$schema": "urn:smarty-cab:entity:3",
		"version": 3,
		"name": "app",
		"collections": [
			{
				"name": "items",
				"fields": [
					{"name": "title", "type": "string", "required": true},
					{"name": "status", "type": "string"},
					{"name": "score", "type": "number"},
					{"name": "tags", "type": "json"},
					{"name": "email", "type": "string", "pii": true},
					{"name": "startAt", "type": "datetime"},
					{"name": "endAt", "type": "datetime"}
				]
			}
		]
	}`)
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "app", Name: "app", EntityModel: model}); err != nil {
		t.Fatal(err)
	}
	records := []struct {
		id   string
		data map[string]any
	}{
		{"i1", map[string]any{"title": "Ёлка 100% скидка", "status": "open", "score": float64(10), "tags": []any{"vip", "winter"}, "email": "alice@example.com", "startAt": "2026-12-01T22:30:00Z", "endAt": "2026-12-03T10:00:00Z"}},
		{"i2", map[string]any{"title": "Елка 100_скидка", "status": "won", "score": float64(25), "tags": []any{"summer"}, "email": "bob@example.com", "startAt": "2026-12-10T12:00:00Z", "endAt": "2026-12-10T14:00:00Z"}},
		{"i3", map[string]any{"title": "Plain Deal", "status": "lost", "score": float64(50), "tags": []any{"vip", "urgent"}, "email": "carol@example.com", "startAt": "2026-12-31T22:30:00Z", "endAt": "2027-01-02T10:00:00Z"}},
	}
	for _, r := range records {
		if _, err := svc.CreateRecord(ctx, admin, "app", "items", r.id, r.data); err != nil {
			t.Fatal(err)
		}
	}
	m := openMeta(t, ":memory:")
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	return &client{t: t, h: p.Handler()}, p
}

func TestR7ServerQuery_OperatorsRangePIIAndStreamedCSV(t *testing.T) {
	c, _ := setupServerQueryPanel(t)
	c.login("admin", "admin@123")

	// 1. contains: case-insensitive Unicode, ё != е, literal % and _
	rw, out := c.do("GET", "/admin/api/resources/app/items/records?filter.title.contains="+url.QueryEscape("ёлка 100%"), nil)
	if rw.Code != http.StatusOK || int(out["total"].(float64)) != 1 {
		t.Fatalf("contains ёлка 100%%: code=%d total=%v body=%s", rw.Code, out["total"], rw.Body.String())
	}
	rw, out = c.do("GET", "/admin/api/resources/app/items/records?filter.title.contains="+url.QueryEscape("елка 100_"), nil)
	if rw.Code != http.StatusOK || int(out["total"].(float64)) != 1 {
		t.Fatalf("contains елка 100_: code=%d total=%v body=%s", rw.Code, out["total"], rw.Body.String())
	}

	// 2. in operator
	rw, out = c.do("GET", "/admin/api/resources/app/items/records?filter.status.in=open,won", nil)
	if rw.Code != http.StatusOK || int(out["total"].(float64)) != 2 {
		t.Fatalf("in open,won: code=%d total=%v", rw.Code, out["total"])
	}

	// 3. hasAny operator on JSON array tags
	rw, out = c.do("GET", "/admin/api/resources/app/items/records?filter.tags.hasAny=vip,other", nil)
	if rw.Code != http.StatusOK || int(out["total"].(float64)) != 2 {
		t.Fatalf("hasAny vip: code=%d total=%v", rw.Code, out["total"])
	}

	// 4. range operator: numeric inclusive bounds [10, 25] -> matches i1 (10) and i2 (25), excludes i3 (50)
	rw, out = c.do("GET", "/admin/api/resources/app/items/records?filter.score.from=10&filter.score.to=25", nil)
	if rw.Code != http.StatusOK || int(out["total"].(float64)) != 2 {
		t.Fatalf("numeric range [10,25]: code=%d total=%v", rw.Code, out["total"])
	}

	// 5. range operator: ISO date inclusive upper bound 2026-12-10 -> passes exclusive 2026-12-11 to server, matching i1 and i2
	rw, out = c.do("GET", "/admin/api/resources/app/items/records?filter.startAt.from=2026-12-01&filter.startAt.to=2026-12-10", nil)
	if rw.Code != http.StatusOK || int(out["total"].(float64)) != 2 {
		t.Fatalf("date range [2026-12-01,2026-12-10]: code=%d total=%v", rw.Code, out["total"])
	}

	// 6. JSON query parsed via domain.DecodeListQuery
	qJSON := `{"filters":[{"op":"hasAny","field":"tags","values":["urgent"]}]}`
	rw, out = c.do("GET", "/admin/api/resources/app/items/records?query="+url.QueryEscape(qJSON), nil)
	if rw.Code != http.StatusOK || int(out["total"].(float64)) != 1 {
		t.Fatalf("DecodeListQuery JSON: code=%d total=%v body=%s", rw.Code, out["total"], rw.Body.String())
	}

	// 7. Streamed CSV export with visible columns + SQL predicate
	rw, _ = c.do("GET", "/admin/api/resources/app/items/export.csv?columns=title,status&filter.tags.hasAny=vip", nil)
	if rw.Code != http.StatusOK {
		t.Fatalf("export.csv: %d %s", rw.Code, rw.Body.String())
	}
	csvText := rw.Body.String()
	if !strings.Contains(csvText, "id,title,status,createdAt,updatedAt") || strings.Contains(csvText, ",score,") {
		t.Fatalf("unexpected csv header: %s", csvText)
	}
	if !strings.Contains(csvText, "Plain Deal") || strings.Contains(csvText, "Елка") {
		t.Fatalf("unexpected csv filtered rows: %s", csvText)
	}

	// 8. Calendar: SQL range + multi-day + user-timezone placement
	// i1 starts 2026-12-01T22:30:00Z -> in Europe/Moscow (UTC+3) that is 2026-12-02 01:30!
	// i3 starts 2026-12-31T22:30:00Z -> in Europe/Moscow (UTC+3) that is 2027-01-01 01:30 (not in Dec 2026!).
	rw, cal := c.do("GET", "/admin/api/plugins/calendar?month=2026-12&tz=Europe/Moscow&resource=app/items", nil)
	if rw.Code != http.StatusOK {
		t.Fatalf("calendar: %d %s", rw.Code, rw.Body.String())
	}
	evs := cal["events"].([]any)
	if len(evs) != 2 {
		t.Fatalf("expected 2 events in Dec 2026 (Europe/Moscow), got %d: %s", len(evs), rw.Body.String())
	}
	foundMulti := false
	for _, raw := range evs {
		ev := raw.(map[string]any)
		if ev["id"] == "i1" {
			days := ev["days"].([]any)
			if len(days) == 2 && days[0] == "2026-12-02" && days[1] == "2026-12-03" {
				foundMulti = true
			}
		}
	}
	if !foundMulti {
		t.Fatalf("expected i1 to span 2026-12-02..2026-12-03 in Europe/Moscow: %s", rw.Body.String())
	}

	// 9. PII filter without pii permission -> HTTP 403
	rw, _ = c.do("POST", "/admin/api/plugins/impersonate", map[string]any{"username": "viewer"})
	if rw.Code != http.StatusOK {
		t.Fatalf("impersonate viewer: %d", rw.Code)
	}
	rw, _ = c.do("GET", "/admin/api/resources/app/items/records?filter.email.contains=alice", nil)
	if rw.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer filtering on PII field, got %d %s", rw.Code, rw.Body.String())
	}
	rw, _ = c.do("GET", "/admin/api/resources/app/items/export.csv?filter.email.contains=alice", nil)
	if rw.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer exporting with PII filter, got %d %s", rw.Code, rw.Body.String())
	}
}
