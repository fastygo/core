package panel_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

func seedSLODataset(t *testing.T, n int) (*panel.Panel, *client) {
	t.Helper()
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if _, err := svc.CreateRecord(ctx, admin, "sales", "deals", fmt.Sprintf("d%05d", i), map[string]any{
			"title": fmt.Sprintf("Deal %05d", i), "pipeline": "default", "stage": "new", "status": "open", "amount": float64(i), "lastActivityAt": "2026-12-01",
		}); err != nil {
			t.Fatal(err)
		}
	}
	m := openMeta(t, ":memory:")
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: p.Handler()}
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		t.Fatalf("login %d", code)
	}
	return p, c
}

// TestSLOListP95 measures list latency over 10,000 records and fails when p95 exceeds 300 ms.
// It runs only when CORE_SLO=1 (CI SLO step), so ordinary test runs stay fast.
func TestSLOListP95(t *testing.T) {
	if os.Getenv("CORE_SLO") != "1" {
		t.Skip("set CORE_SLO=1 to measure SLOs")
	}
	p, c := seedSLODataset(t, 10000)
	var samples []time.Duration
	for i := 0; i < 40; i++ {
		start := time.Now()
		rec, _ := c.do("GET", "/admin/api/resources/sales/deals/records?sort=title&perPage=25", nil)
		samples = append(samples, time.Since(start))
		if rec.Code != http.StatusOK {
			t.Fatalf("list %d", rec.Code)
		}
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	p95 := samples[(len(samples)*95)/100-1]
	t.Logf("list p95 over 10000 records: %s", p95)
	if p95 > 300*time.Millisecond {
		t.Fatalf("list p95 %s exceeds 300ms", p95)
	}
	if _, errs := p.HTTPStats(); errs != 0 {
		t.Fatalf("unexpected 5xx responses: %d", errs)
	}
}

// TestSLODashboardP95 measures dashboard latency over 10,000 records and fails when p95 exceeds 500 ms.
func TestSLODashboardP95(t *testing.T) {
	if os.Getenv("CORE_SLO") != "1" {
		t.Skip("set CORE_SLO=1 to measure SLOs")
	}
	p, c := seedSLODataset(t, 10000)
	var samples []time.Duration
	for i := 0; i < 20; i++ {
		start := time.Now()
		rec, _ := c.do("GET", "/admin/api/dashboard", nil)
		samples = append(samples, time.Since(start))
		if rec.Code != http.StatusOK {
			t.Fatalf("dashboard %d", rec.Code)
		}
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	p95 := samples[(len(samples)*95)/100-1]
	t.Logf("dashboard p95 over 10000 records: %s", p95)
	if p95 > 500*time.Millisecond {
		t.Fatalf("dashboard p95 %s exceeds 500ms", p95)
	}
	if _, errs := p.HTTPStats(); errs != 0 {
		t.Fatalf("unexpected 5xx responses: %d", errs)
	}
}

// TestHTTPStatusGateAndLogging verifies structured HTTP status logging and zero 5xx responses on core routes.
func TestHTTPStatusGateAndLogging(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st, Logger: logger})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: p.Handler()}
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		t.Fatalf("login %d", code)
	}
	for _, path := range []string{
		"/admin/api/roles",
		"/admin/api/dashboard",
		"/admin/api/resources/sales/deals/records",
		"/admin/api/auth/me",
	} {
		rec, _ := c.do("GET", path, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d", path, rec.Code)
		}
	}
	total, errs := p.HTTPStats()
	if total < 5 || errs != 0 {
		t.Fatalf("HTTPStats total=%d 5xx=%d", total, errs)
	}
	if !strings.Contains(logBuf.String(), `"msg":"http.request"`) || !strings.Contains(logBuf.String(), `"status":200`) {
		t.Fatalf("expected structured http.request logs, got: %s", logBuf.String())
	}
}
