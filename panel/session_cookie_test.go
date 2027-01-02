package panel_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == "laravel_session" {
			return ck
		}
	}
	return nil
}

func TestGuestRefreshDoesNotRewriteSessionCookie(t *testing.T) {
	forEachOverlapStore(t, func(t *testing.T, f *overlapFixture) {
		c := &client{t: t, h: f.h}
		req := httptest.NewRequest(http.MethodGet, "/admin/", nil)
		rec := httptest.NewRecorder()
		c.h.ServeHTTP(rec, req)
		guest := sessionCookie(rec)
		if guest == nil || guest.Value == "" {
			t.Fatal("first visit did not set a session cookie")
		}

		req = httptest.NewRequest(http.MethodGet, "/admin/api/auth/options", nil)
		req.AddCookie(guest)
		rec = httptest.NewRecorder()
		c.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("options: %d %s", rec.Code, rec.Body)
		}
		if ck := sessionCookie(rec); ck != nil {
			t.Fatalf("guest refresh rewrote the session cookie: %s", ck.Value)
		}

		if code := c.login("admin", "admin@123"); code != http.StatusOK {
			t.Fatalf("login: %d", code)
		}
		if c.cookie == nil || c.cookie.Value == "" {
			t.Fatal("login did not set the authenticated session cookie")
		}
	})
}
