package panel_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

func TestTenantNoJSFallback(t *testing.T) {
	m := openMeta(t, ":memory:")
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(`<html><head></head><body><div id="app"></div></body></html>`)}}
	c, _, _ := newTestPanel(t, nil, m, panel.Config{Dev: true, UI: ui, Tenancy: &panel.Tenancy{Of: func(context.Context, meta.Session) []panel.Tenant {
		return []panel.Tenant{{ID: "default", Name: "HQ <Main>"}, {ID: "eu", Name: "Europe"}}
	}}})
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		for _, ck := range c.cookies {
			req.AddCookie(ck)
		}
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		rec := httptest.NewRecorder()
		c.h.ServeHTTP(rec, req)
		for _, ck := range rec.Result().Cookies() {
			if ck.MaxAge >= 0 && ck.Value != "" {
				c.cookies[ck.Name] = ck
			}
		}
		return rec
	}
	page := do("GET", "/admin/", "")
	for _, want := range []string{`<noscript>`, `method="post"`, `name="id"`, `>Switch</button>`, `HQ &lt;Main&gt;`} {
		if !strings.Contains(page.Body.String(), want) {
			t.Fatalf("fallback missing %q: %d %s", want, page.Code, page.Body)
		}
	}
	if rec := do("POST", "/admin/api/tenant", url.Values{"id": {"eu"}}.Encode()); rec.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF: %d", rec.Code)
	}
	if rec := do("POST", "/admin/api/tenant", url.Values{"id": {"other"}, "csrf": {c.csrf}}.Encode()); rec.Code != http.StatusForbidden {
		t.Fatalf("unknown tenant: %d", rec.Code)
	}
	rec := do("POST", "/admin/api/tenant", url.Values{"id": {"eu"}, "csrf": {c.csrf}}.Encode())
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/" {
		t.Fatalf("fallback submit: %d %s %s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	meRec, meOut := c.do("GET", "/admin/api/auth/me", nil)
	if meRec.Code != http.StatusOK {
		t.Fatalf("me after switch: %d", meRec.Code)
	}
	tnt := meOut["tenancy"].(map[string]any)["current"].(map[string]any)["id"]
	if tnt != "eu" {
		t.Fatalf("saved tenant = %v, want eu", tnt)
	}
}
