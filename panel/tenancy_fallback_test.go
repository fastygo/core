package panel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/fastygo/core/meta"
)

func TestTenantNoJSFallback(t *testing.T) {
	ctx := context.Background()
	m, err := meta.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(`<html><head></head><body><div id="app"></div></body></html>`)}}
	p := New(nil, m, Config{Dev: true, UI: ui, Tenancy: &Tenancy{Of: func(context.Context, meta.Session) []Tenant {
		return []Tenant{{ID: "default", Name: "HQ <Main>"}, {ID: "eu", Name: "Europe"}}
	}}})
	s := meta.Session{TokenHash: hashToken("token"), UserID: "admin", Username: "admin", Role: "admin", CSRF: "csrf-token", ExpiresAt: time.Now().Add(time.Hour)}
	if err := m.PutSession(ctx, s); err != nil {
		t.Fatal(err)
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "token"})
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		rec := httptest.NewRecorder()
		p.Handler().ServeHTTP(rec, req)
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
	if rec := do("POST", "/admin/api/tenant", url.Values{"id": {"other"}, "csrf": {"csrf-token"}}.Encode()); rec.Code != http.StatusForbidden {
		t.Fatalf("unknown tenant: %d", rec.Code)
	}
	rec := do("POST", "/admin/api/tenant", url.Values{"id": {"eu"}, "csrf": {"csrf-token"}}.Encode())
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/" {
		t.Fatalf("fallback submit: %d %s %s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	saved, err := m.Session(ctx, s.TokenHash)
	if err != nil || saved.TenantID != "eu" {
		t.Fatalf("saved tenant: %+v %v", saved, err)
	}
}
