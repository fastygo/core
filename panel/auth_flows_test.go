package panel_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/core/panel"
)

func testTOTP(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		t.Fatalf("decode totp secret: %v", err)
	}
	counter := uint64(at.Unix() / 30)
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := (binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff) % 1000000
	return fmt.Sprintf("%06d", code)
}

func TestRememberMeAndIdleTimeoutClearsRemember(t *testing.T) {
	c, p, env := newTestPanel(t, nil, openMeta(t, ":memory:"), panel.Config{Dev: true})
	rec, out := c.do("POST", "/admin/api/auth/login", map[string]any{
		"username": "admin",
		"password": "admin@123",
		"remember": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("remember login: %d %s", rec.Code, rec.Body)
	}
	c.csrf, _ = out["csrf"].(string)

	var hasRemember bool
	for name := range c.cookies {
		if strings.HasPrefix(name, "remember_web") {
			hasRemember = true
		}
	}
	if !hasRemember {
		t.Fatalf("expected remember_web cookie, got cookies: %v", c.cookies)
	}

	// Clearing the database sessions table simulates a browser restart with only the remember cookie.
	if _, err := env.db.ExecContext(context.Background(), "DELETE FROM sessions"); err != nil {
		t.Fatal(err)
	}
	delete(c.cookies, "laravel_session")
	c.cookie = nil

	rec, out = c.do("GET", "/admin/api/auth/me", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("remember-me restore failed: %d %s", rec.Code, rec.Body)
	}
	c.csrf, _ = out["csrf"].(string)

	// Idle timeout must log out AND invalidate remember-me so it cannot bypass idle expiry.
	panel.SetTestIdleTimeout(p, 200*time.Millisecond)
	time.Sleep(300 * time.Millisecond)
	rec, _ = c.do("GET", "/admin/api/auth/me", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after idle timeout, got %d %s", rec.Code, rec.Body)
	}
	// A subsequent request with remaining cookies must still be unauthenticated.
	rec, _ = c.do("GET", "/admin/api/auth/me", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("remember-me bypassed idle timeout: %d %s", rec.Code, rec.Body)
	}
}

func TestTwoFactorFullLifecycle(t *testing.T) {
	c, _, _ := newTestPanel(t, nil, openMeta(t, ":memory:"), panel.Config{Dev: true})
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}

	// 1. Enable 2FA.
	rec, out := c.do("POST", "/admin/api/profile/two-factor/enable", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable 2fa: %d %s", rec.Code, rec.Body)
	}
	secret, _ := out["secret"].(string)
	qrSVG, _ := out["qrSvg"].(string)
	if secret == "" || !strings.Contains(qrSVG, "<svg") {
		t.Fatalf("expected secret and svg, got %v", out)
	}

	// 2. Confirm 2FA with valid TOTP (previous step within ±1 skew window so challenge step is fresh).
	rec, out = c.do("POST", "/admin/api/profile/two-factor/confirm", map[string]string{
		"code": testTOTP(t, secret, time.Now().Add(-30*time.Second)),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm 2fa: %d %s", rec.Code, rec.Body)
	}
	rawCodes, _ := out["recoveryCodes"].([]any)
	if len(rawCodes) < 4 {
		t.Fatalf("expected recovery codes, got %v", out)
	}
	recoveryCode, _ := rawCodes[0].(string)

	// 3. Logout and sign in -> 202 twoFactorRequired -> TOTP challenge.
	c.do("POST", "/admin/api/auth/logout", nil)
	rec, out = c.do("POST", "/admin/api/auth/login", map[string]any{
		"username": "admin",
		"password": "admin@123",
	})
	if rec.Code != http.StatusAccepted || out["twoFactorRequired"] != true {
		t.Fatalf("expected 202 twoFactorRequired, got %d %s", rec.Code, rec.Body)
	}
	rec, out = c.do("POST", "/admin/api/auth/two-factor-challenge", map[string]string{
		"code": testTOTP(t, secret, time.Now()),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("totp challenge: %d %s", rec.Code, rec.Body)
	}
	c.csrf, _ = out["csrf"].(string)

	// 4. Logout and sign in using a recovery code.
	c.do("POST", "/admin/api/auth/logout", nil)
	rec, _ = c.do("POST", "/admin/api/auth/login", map[string]any{
		"username": "admin",
		"password": "admin@123",
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 before recovery challenge, got %d", rec.Code)
	}
	rec, out = c.do("POST", "/admin/api/auth/two-factor-challenge", map[string]string{
		"recoveryCode": recoveryCode,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("recovery code challenge: %d %s", rec.Code, rec.Body)
	}
	c.csrf, _ = out["csrf"].(string)

	// 5. Regenerate recovery codes (auto-confirmed by test client).
	rec, out = c.do("POST", "/admin/api/profile/two-factor/recovery-codes", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("regenerate recovery codes: %d %s", rec.Code, rec.Body)
	}
	if codes, _ := out["recoveryCodes"].([]any); len(codes) < 4 {
		t.Fatalf("expected new recovery codes, got %v", out)
	}

	// 6. Disable 2FA and verify normal login succeeds without challenge.
	rec, _ = c.do("POST", "/admin/api/profile/two-factor/disable", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable 2fa: %d %s", rec.Code, rec.Body)
	}
	c.do("POST", "/admin/api/auth/logout", nil)
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		t.Fatalf("login after disabling 2fa: %d", code)
	}
}

func TestPasswordResetAndProfileCredentials(t *testing.T) {
	c, _, env := newTestPanel(t, nil, openMeta(t, ":memory:"), panel.Config{Dev: true})

	// 1. Request password reset link.
	rec, _ := c.do("POST", "/admin/api/auth/forgot-password", map[string]string{
		"email": "admin@localhost",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("forgot-password: %d %s", rec.Code, rec.Body)
	}
	em := env.mail.Last()
	if em == nil {
		t.Fatal("expected password reset email to be sent")
	}
	re := regexp.MustCompile(`https?://[^\s"'<>]+/admin/reset-password/([^?\s"'<>]+)\?[^\s"'<>]*`)
	match := re.FindStringSubmatch(em.Text + " " + em.HTML)
	if len(match) < 2 {
		t.Fatalf("reset URL not found in email: text=%q", em.Text)
	}
	resetURL, err := url.Parse(match[0])
	if err != nil {
		t.Fatal(err)
	}
	token := match[1]
	email := resetURL.Query().Get("email")
	if email == "" {
		email = "admin@localhost"
	}

	// 2. Complete password reset.
	rec, _ = c.do("POST", "/admin/api/auth/reset-password", map[string]string{
		"token":    token,
		"email":    email,
		"password": "new-password-123",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("reset-password: %d %s", rec.Code, rec.Body)
	}
	if code := c.login("admin", "admin@123"); code != http.StatusUnauthorized {
		t.Fatalf("old password should fail, got %d", code)
	}
	if code := c.login("admin", "new-password-123"); code != http.StatusOK {
		t.Fatalf("login with reset password: %d", code)
	}

	// 3. Profile password change.
	rec, pwOut := c.do("POST", "/admin/api/profile/password", map[string]string{
		"currentPassword": "new-password-123",
		"newPassword":     "profile-pass-456",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("profile password change: %d %s", rec.Code, rec.Body)
	}
	c.pass = "profile-pass-456"
	if tok, ok := pwOut["csrf"].(string); ok && tok != "" {
		c.csrf = tok
	}

	// 4. Profile email change.
	rec, _ = c.do("POST", "/admin/api/profile/email", map[string]string{
		"currentPassword": "profile-pass-456",
		"email":           "owner@example.com",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("profile email change: %d %s", rec.Code, rec.Body)
	}
	c.do("POST", "/admin/api/auth/logout", nil)
	if code := c.login("owner@example.com", "profile-pass-456"); code != http.StatusOK {
		t.Fatalf("login with updated email & password: %d", code)
	}
}
