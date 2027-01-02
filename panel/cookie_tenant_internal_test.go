package panel

import (
	"encoding/json"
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
	if req.Header.Get(TenantHeader) != "" {
		return
	}
	if id := cookieTenantID(h, req.Cookies()); id != "" {
		req.Header.Set(TenantHeader, id)
	}
}
