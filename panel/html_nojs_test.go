package panel_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fastygo/server/pkg/domain"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

func htmlNoJSPanel(t *testing.T, html bool, deals int) (http.Handler, *http.Cookie) {
	t.Helper()
	ctx := context.Background()
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	admin := domain.OfflinePrincipal{}
	if _, err := svc.CreateDataset(ctx, admin, domain.Dataset{ID: "sales", Name: "sales", EntityModel: salesModel(t)}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < deals; i++ {
		status := "open"
		if i%2 == 1 {
			status = "won"
		}
		if _, err := svc.CreateRecord(ctx, admin, "sales", "deals", fmt.Sprintf("d%03d", i), map[string]any{
			"title": fmt.Sprintf("Deal %03d", i), "pipeline": "default", "stage": "new", "status": status, "lastActivityAt": "2026-12-01",
		}); err != nil {
			t.Fatal(err)
		}
	}
	m := openMeta(t, ":memory:")
	p := panel.New(svc, m, panel.Config{Dev: true, Media: st, HTMLRuntime: html})
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	h := p.Handler()
	form := url.Values{"username": {"admin"}, "password": {"admin@123"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if html {
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("login %d", rec.Code)
		}
		return h, rec.Result().Cookies()[0]
	}
	return h, nil
}

func get(h http.Handler, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(c)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHTMLRuntimeNoJSChromeTabsPaginationAndPrefs(t *testing.T) {
	h, session := htmlNoJSPanel(t, true, 60)

	body := get(h, "/admin/r/sales/deals", session).Body.String()
	for _, want := range []string{
		`<details class="nav-disclosure"`, `<details class="menu account-menu">`,
		`<dialog class="sheet" id="nav-sheet" aria-label="Menu">`,
		`action="/admin/prefs"`, `<nav class="tabs" aria-label="Tabs">`, "tab=open",
		`<nav class="pagination" aria-label="Pagination">`, "page=2", "Page 1 of 3",
		`data-theme="system"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("list is missing %s", want)
		}
	}
	if strings.Contains(body, "<script") {
		t.Error("HTML runtime must not need scripts")
	}
	if strings.Contains(body, "Deal 030") {
		t.Error("first page should hold 25 records")
	}

	// Tab link filters without JavaScript.
	body = get(h, "/admin/r/sales/deals?tab=won", session).Body.String()
	if !strings.Contains(body, `aria-current="page">won`) || !strings.Contains(body, "30 records") {
		t.Errorf("tab filter: %s", body)
	}

	// Pagination link shows the next slice.
	body = get(h, "/admin/r/sales/deals?page=3", session).Body.String()
	if !strings.Contains(body, "Page 3 of 3") || !strings.Contains(body, `>Previous<`) || strings.Contains(body, `>Next<`) {
		t.Errorf("last page: %s", body)
	}

	// Menu sheet opens through ?menu=1 with a native dialog.
	body = get(h, "/admin/r/sales/deals?menu=1", session).Body.String()
	if !strings.Contains(body, `<dialog class="sheet" id="nav-sheet" open`) {
		t.Errorf("menu sheet not open: %s", body)
	}

	// Theme preference form stores a cookie; the next response is rendered dark by the server.
	csrf := ""
	if i := strings.Index(body, `name="csrf" value="`); i >= 0 {
		csrf = body[i+len(`name="csrf" value="`):]
		csrf = csrf[:strings.Index(csrf, `"`)]
	}
	form := url.Values{"csrf": {csrf}, "theme": {"dark"}, "return": {"/admin/r/sales/deals"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/prefs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(session)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/r/sales/deals" {
		t.Fatalf("prefs post: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	var theme *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "adminity.theme" {
			theme = c
		}
	}
	if theme == nil || theme.Value != "dark" {
		t.Fatalf("theme cookie not set: %v", rec.Result().Cookies())
	}
	body = get(h, "/admin/r/sales/deals", session, theme).Body.String()
	if !strings.Contains(body, `class="dark"`) || !strings.Contains(body, `data-theme="dark"`) {
		t.Errorf("dark theme not rendered by the server: %s", body[:300])
	}

	// Open redirect through return is rejected.
	form = url.Values{"csrf": {csrf}, "theme": {"light"}, "return": {"https://evil.example/"}}
	req = httptest.NewRequest(http.MethodPost, "/admin/prefs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(session)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Location") != "/admin/" {
		t.Errorf("open redirect not rejected: %s", rec.Header().Get("Location"))
	}

	// Bad CSRF is rejected.
	form = url.Values{"csrf": {"wrong"}, "theme": {"light"}}
	req = httptest.NewRequest(http.MethodPost, "/admin/prefs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(session)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("prefs csrf: %d", rec.Code)
	}
}

func TestSvelteShellStampsCookieThemeWithoutFlash(t *testing.T) {
	st := openCore(t)
	svc := service.NewCoreService(st, st, st, st, st)
	m := openMeta(t, ":memory:")
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html>\n<html lang=\"en\">\n<head></head><body><div id=\"app\"></div></body></html>")}}
	pn := panel.New(svc, m, panel.Config{Dev: true, Media: st, UI: ui})
	h := pn.Handler()
	body := get(h, "/admin/").Body.String()
	if !strings.Contains(body, `<html lang="en" data-theme="system" data-skin="sky" data-density="comfortable">`) || strings.Contains(body, `class="dark"`) {
		t.Errorf("default shell: %s", body[:min(len(body), 400)])
	}
	body = get(h, "/admin/", &http.Cookie{Name: "adminity.theme", Value: "dark"}, &http.Cookie{Name: "adminity.skin", Value: "grafite"}, &http.Cookie{Name: "adminity.locale", Value: "ru"}).Body.String()
	if !strings.Contains(body, `<html class="dark" lang="ru" data-theme="dark" data-skin="grafite" data-density="comfortable">`) {
		t.Errorf("cookie theme not stamped: %s", body[:min(len(body), 400)])
	}
	// Unknown cookie values fall back to defaults.
	body = get(h, "/admin/", &http.Cookie{Name: "adminity.theme", Value: `"><script>`}).Body.String()
	if !strings.Contains(body, `data-theme="system"`) || strings.Contains(body, `<script>"`) {
		t.Errorf("invalid cookie accepted: %s", body[:min(len(body), 400)])
	}
}
