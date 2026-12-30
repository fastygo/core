package panel_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

func TestHTMLRuntimeRendersWithoutJavaScript(t *testing.T) {
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	if _, err := svc.CreateDataset(ctx, domain.OfflinePrincipal{}, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctx, domain.OfflinePrincipal{}, "sales", "deals", "d1", map[string]any{"title": "Website", "pipeline": "default", "stage": "new", "status": "open", "lastActivityAt": "2026-12-01"}); err != nil {
		t.Fatal(err)
	}
	m := openMeta(t, ":memory:")
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st, HTMLRuntime: true})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	h := p.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/r/sales/deals", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `<form method="post" action="/admin/login"`) || strings.Contains(rec.Body.String(), "<script") {
		t.Fatalf("login page: %d %s", rec.Code, rec.Body.String())
	}

	form := url.Values{"username": {"admin"}, "password": {"admin@123"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login post: %d %s", rec.Code, rec.Body.String())
	}
	cookie := rec.Result().Cookies()[0]

	req = httptest.NewRequest(http.MethodGet, "/admin/r/sales/deals", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Body)
	if rec.Code != 200 || !strings.Contains(string(body), "Website") || strings.Contains(string(body), "<script") {
		t.Fatalf("list: %d %s", rec.Code, body)
	}

	req = httptest.NewRequest(http.MethodGet, "/admin/r/sales/deals/d1", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Website") {
		t.Fatalf("detail: %d %s", rec.Code, rec.Body.String())
	}
}
