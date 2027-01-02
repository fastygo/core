package panel_test

import (
	"encoding/json"
	"github.com/fastygo/core/panel"
	"net/http"
	"net/http/httptest"
)

// cookieTenantID reads the tenant the cookie session currently uses, the way the UI does from /api/meta.
func cookieTenantID(h http.Handler, cookies []*http.Cookie) string {
	req := httptest.NewRequest(http.MethodGet, "/admin/api/meta", nil)
	for _, ck := range cookies {
		if ck != nil && ck.MaxAge >= 0 && ck.Value != "" {
			req.AddCookie(ck)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	tn, _ := m["tenancy"].(map[string]any)
	cur, _ := tn["current"].(map[string]any)
	id, _ := cur["id"].(string)
	return id
}

// setCookieTenantHeader makes a cookie-authenticated request carry the tenant the test client displays.
func setCookieTenantHeader(req *http.Request, h http.Handler) {
	if req.Header.Get(panel.TenantHeader) != "" {
		return
	}
	if id := cookieTenantID(h, req.Cookies()); id != "" {
		req.Header.Set(panel.TenantHeader, id)
	}
}

func (c *client) allCookies() []*http.Cookie {
	out := make([]*http.Cookie, 0, len(c.cookies)+1)
	for _, ck := range c.cookies {
		out = append(out, ck)
	}
	if c.cookie != nil {
		out = append(out, c.cookie)
	}
	return out
}
