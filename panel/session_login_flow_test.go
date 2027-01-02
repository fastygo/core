package panel_test

import (
	"net/http"
	"testing"
	"time"
)

// TestHTTPLoginTwoFactorRecoveryFlow walks a real sign-in through the
// concurrent session store: login (which rotates the session ID), a later
// authenticated request, password confirmation, two-factor enable and
// confirm (which rotates the ID again and ends the user's other sessions),
// and recovery code regeneration. Every step after login must stay signed in.
func TestHTTPLoginTwoFactorRecoveryFlow(t *testing.T) {
	forEachOverlapStore(t, func(t *testing.T, f *overlapFixture) {
		if f.kind == "memory" {
			// Only database stores track the user's other sessions.
			t.Skip("DestroyOtherSessions needs a database session store")
		}
		// A browser loads the sign-in page first, so login rotates an existing
		// guest session and leaves a lineage record for the new ID.
		c := &client{t: t, h: f.h}
		c.send(http.MethodGet, "/admin/api/auth/me", nil)
		if code := c.login("admin", "admin@123"); code != http.StatusOK {
			t.Fatalf("login: %d", code)
		}
		c.noConfirm = true
		rec, out := c.send(http.MethodGet, "/admin/api/auth/me", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("authenticated request after login: %d %s", rec.Code, rec.Body)
		}
		if csrf, _ := out["csrf"].(string); csrf != "" {
			c.csrf = csrf
		}

		rec, _ = c.send(http.MethodPost, "/admin/api/auth/confirm", map[string]string{"password": "admin@123"})
		if rec.Code != http.StatusOK {
			t.Fatalf("password confirmation: %d %s", rec.Code, rec.Body)
		}
		rec, out = c.send(http.MethodPost, "/admin/api/profile/two-factor/enable", map[string]string{})
		if rec.Code != http.StatusOK {
			t.Fatalf("enable two-factor: %d %s", rec.Code, rec.Body)
		}
		secret, _ := out["secret"].(string)
		if secret == "" {
			t.Fatalf("enable two-factor returned no secret: %s", rec.Body)
		}
		rec, out = c.send(http.MethodPost, "/admin/api/profile/two-factor/confirm", map[string]string{
			"code": testTOTP(t, secret, time.Now().Add(-30*time.Second)),
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("confirm two-factor: %d %s", rec.Code, rec.Body)
		}
		if codes, _ := out["recoveryCodes"].([]any); len(codes) == 0 {
			t.Fatalf("confirm two-factor returned no recovery codes: %s", rec.Body)
		}

		rec, out = c.send(http.MethodGet, "/admin/api/auth/me", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("session ended after two-factor confirm: %d %s", rec.Code, rec.Body)
		}
		if csrf, _ := out["csrf"].(string); csrf != "" {
			c.csrf = csrf
		}
		rec, _ = c.send(http.MethodPost, "/admin/api/auth/confirm", map[string]string{"password": "admin@123"})
		if rec.Code != http.StatusOK {
			t.Fatalf("password confirmation after two-factor confirm: %d %s", rec.Code, rec.Body)
		}
		rec, out = c.send(http.MethodPost, "/admin/api/profile/two-factor/recovery-codes", map[string]string{})
		if rec.Code != http.StatusOK {
			t.Fatalf("recovery codes after two-factor confirm: %d %s", rec.Code, rec.Body)
		}
		if codes, _ := out["recoveryCodes"].([]any); len(codes) == 0 {
			t.Fatalf("recovery code regeneration returned no codes: %s", rec.Body)
		}
		rec, _ = c.send(http.MethodGet, "/admin/api/profile", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("profile after recovery codes: %d %s", rec.Code, rec.Body)
		}
	})
}
