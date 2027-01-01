package panel_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/auth/config"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

// adminityRuntimeConfig is the configuration a tenant uses before the auth
// constructor saves one.
func adminityRuntimeConfig() config.Config {
	cfg := config.Defaults()
	cfg.Remember.Enabled = true
	cfg.TwoFactor.Enabled = true
	cfg.PasswordReset.Enabled = true
	cfg.EmailVerification.Enabled = false
	cfg.IdleTimeout.Minutes = 30
	cfg.PasswordConfirmation.WithinMinutes = 15
	return cfg
}

func saveConstructorConfig(t *testing.T, c *client, cfg config.Config) {
	t.Helper()
	rec, _ := c.do("PUT", "/admin/api/auth-constructor", cfg)
	if rec.Code != http.StatusOK {
		t.Fatalf("save constructor config: %d %s", rec.Code, rec.Body)
	}
}

func authOptions(t *testing.T, c *client) map[string]any {
	t.Helper()
	rec, out := c.do("GET", "/admin/api/auth/options", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("options: %d %s", rec.Code, rec.Body)
	}
	return out
}

func hasRememberCookie(c *client) bool {
	for name, ck := range c.cookies {
		if strings.HasPrefix(name, "remember_web") && ck.Value != "" && ck.MaxAge >= 0 {
			return true
		}
	}
	return false
}

func errorCodeOf(out map[string]any) string {
	if e, ok := out["error"].(map[string]any); ok {
		code, _ := e["code"].(string)
		return code
	}
	return ""
}

func TestRuntimeUsesAdminityDefaultsUntilConstructorSaves(t *testing.T) {
	c, _ := setup(t, true)
	opts := authOptions(t, c)
	if opts["remember"] != true || opts["twoFactor"] != true || opts["passwordReset"] != true {
		t.Fatalf("default options: %v", opts)
	}
	rec, meta := c.do("GET", "/admin/api/auth/me", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous me: %d %s", rec.Code, rec.Body)
	}
	_ = meta
	c.login("admin", "admin@123")
	_, m := c.do("GET", "/admin/api/meta", nil)
	if m["idleTimeoutSeconds"] != float64(1800) {
		t.Fatalf("default idleTimeoutSeconds: %v", m["idleTimeoutSeconds"])
	}
}

func TestConstructorConfigChangesRuntimeWithoutRestart(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")

	// Warm the cache with the defaults, then save a changed configuration.
	authOptions(t, c)
	cfg := adminityRuntimeConfig()
	cfg.TwoFactor.Enabled = false
	cfg.PasswordReset.Enabled = false
	cfg.IdleTimeout.Minutes = 5
	saveConstructorConfig(t, c, cfg)

	opts := authOptions(t, c)
	if opts["twoFactor"] != false || opts["passwordReset"] != false {
		t.Fatalf("options after save: %v", opts)
	}
	for _, rt := range []struct{ method, path string }{
		{"POST", "/admin/api/profile/two-factor/enable"},
		{"POST", "/admin/api/auth/two-factor-challenge"},
		{"POST", "/admin/api/auth/forgot-password"},
	} {
		rec, out := c.do(rt.method, rt.path, map[string]any{})
		if rec.Code != http.StatusNotImplemented || !strings.HasSuffix(errorCodeOf(out), "_unavailable") {
			t.Errorf("%s %s with feature off: %d %s", rt.method, rt.path, rec.Code, rec.Body)
		}
	}
	_, m := c.do("GET", "/admin/api/meta", nil)
	if m["idleTimeoutSeconds"] != float64(300) {
		t.Fatalf("idleTimeoutSeconds after save: %v", m["idleTimeoutSeconds"])
	}

	// Turn the features back on and disable remember-me.
	cfg.TwoFactor.Enabled = true
	cfg.PasswordReset.Enabled = true
	cfg.Remember.Enabled = false
	saveConstructorConfig(t, c, cfg)
	opts = authOptions(t, c)
	if opts["twoFactor"] != true || opts["passwordReset"] != true || opts["remember"] != false {
		t.Fatalf("options after second save: %v", opts)
	}
	if rec, _ := c.do("POST", "/admin/api/profile/two-factor/enable", nil); rec.Code != http.StatusOK {
		t.Fatalf("enable 2fa after re-enabling: %d %s", rec.Code, rec.Body)
	}

	fresh := &client{t: t, h: c.h}
	rec, _ := fresh.do("POST", "/admin/api/auth/login", map[string]any{"username": "admin", "password": "admin@123", "remember": true})
	if rec.Code != http.StatusAccepted && rec.Code != http.StatusOK {
		t.Fatalf("login with remember off: %d %s", rec.Code, rec.Body)
	}
	if hasRememberCookie(fresh) {
		t.Fatalf("remember cookie issued although remember is disabled: %v", fresh.cookies)
	}
}

func TestConstructorConfirmTTLAppliesToRuntime(t *testing.T) {
	c, _ := setup(t, true)
	c.login("admin", "admin@123")
	cfg := adminityRuntimeConfig()
	cfg.PasswordConfirmation.WithinMinutes = 60
	saveConstructorConfig(t, c, cfg)
	if rec, _ := c.do("POST", "/admin/api/auth/confirm", map[string]string{"password": "admin@123"}); rec.Code != http.StatusOK {
		t.Fatalf("confirm: %d", rec.Code)
	}
	rec, out := c.do("GET", "/admin/api/auth/confirm", nil)
	if rec.Code != http.StatusOK || out["confirmed"] != true {
		t.Fatalf("confirm status: %d %s", rec.Code, rec.Body)
	}
	exp, err := time.Parse(time.RFC3339, out["expiresAt"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(exp); left < 58*time.Minute || left > 60*time.Minute {
		t.Fatalf("confirmation window from tenant config not honored: %v left", left)
	}
}

func TestPanelIdleOverrideWinsOverTenantConfig(t *testing.T) {
	c, p := setup(t, true)
	c.login("admin", "admin@123")
	cfg := adminityRuntimeConfig()
	cfg.IdleTimeout.Minutes = 0
	saveConstructorConfig(t, c, cfg)
	_, m := c.do("GET", "/admin/api/meta", nil)
	if m["idleTimeoutSeconds"] != float64(0) {
		t.Fatalf("tenant idle disabled: %v", m["idleTimeoutSeconds"])
	}
	panel.SetTestIdleTimeout(p, 700*time.Millisecond)
	_, m = c.do("GET", "/admin/api/meta", nil)
	time.Sleep(800 * time.Millisecond)
	if rec, _ := c.do("GET", "/admin/api/auth/me", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("panel idle override ignored: %d %s", rec.Code, rec.Body)
	}
}

func TestIdleMiddlewareLogsOutAndClearsRemember(t *testing.T) {
	c, p, env := newTestPanel(t, nil, openMeta(t, ":memory:"), panel.Config{Dev: true})
	rec, out := c.do("POST", "/admin/api/auth/login", map[string]any{"username": "admin", "password": "admin@123", "remember": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	c.csrf, _ = out["csrf"].(string)
	if !hasRememberCookie(c) {
		t.Fatalf("no remember cookie: %v", c.cookies)
	}
	panel.SetTestIdleTimeout(p, 200*time.Millisecond)
	time.Sleep(300 * time.Millisecond)
	// A non-API panel route also passes through the idle middleware.
	if rec, _ := c.do("GET", "/admin/api/meta", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("idle session accepted: %d %s", rec.Code, rec.Body)
	}
	if hasRememberCookie(c) {
		t.Fatalf("remember cookie survived idle logout: %v", c.cookies)
	}
	var sessions int
	if err := env.db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM sessions").Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if rec, _ := c.do("GET", "/admin/api/auth/me", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("remember-me bypassed idle timeout: %d %s", rec.Code, rec.Body)
	}
}

func TestSecondRememberMeLoginIssuesUsableCookie(t *testing.T) {
	c, _, env := newTestPanel(t, nil, openMeta(t, ":memory:"), panel.Config{Dev: true})
	loginRemember := func() {
		t.Helper()
		rec, out := c.do("POST", "/admin/api/auth/login", map[string]any{"username": "admin", "password": "admin@123", "remember": true})
		if rec.Code != http.StatusOK {
			t.Fatalf("remember login: %d %s", rec.Code, rec.Body)
		}
		c.csrf, _ = out["csrf"].(string)
		if !hasRememberCookie(c) {
			t.Fatalf("no remember cookie: %v", c.cookies)
		}
	}
	restore := func(step string) {
		t.Helper()
		if _, err := env.db.ExecContext(context.Background(), "DELETE FROM sessions"); err != nil {
			t.Fatal(err)
		}
		delete(c.cookies, "laravel_session")
		c.cookie = nil
		if rec, _ := c.do("GET", "/admin/api/auth/me", nil); rec.Code != http.StatusOK {
			t.Fatalf("%s: remember-me restore failed: %d %s", step, rec.Code, rec.Body)
		}
	}
	loginRemember()
	restore("first login")
	if rec, _ := c.do("POST", "/admin/api/auth/logout", nil); rec.Code != http.StatusOK {
		t.Fatalf("logout: %d", rec.Code)
	}
	loginRemember()
	restore("second login")
}

func TestTenantAuthConfigsAreIsolated(t *testing.T) {
	m := openMeta(t, ":memory:")
	c, _, _ := newTestPanel(t, nil, m, panel.Config{
		Dev: true,
		Tenancy: &panel.Tenancy{
			Of: func(context.Context, meta.Session) []panel.Tenant {
				return []panel.Tenant{{ID: "acme", Name: "Acme"}, {ID: "beta", Name: "Beta"}}
			},
		},
	})
	c.login("admin", "admin@123")
	switchTenant := func(id string) {
		t.Helper()
		if rec, _ := c.do("POST", "/admin/api/tenant", map[string]string{"id": id}); rec.Code != http.StatusOK {
			t.Fatalf("switch to %s: %d %s", id, rec.Code, rec.Body)
		}
	}

	// acme is the first tenant. Disable two-factor authentication and remember-me there.
	acme := adminityRuntimeConfig()
	acme.TwoFactor.Enabled = false
	acme.Remember.Enabled = false
	acme.IdleTimeout.Minutes = 7
	saveConstructorConfig(t, c, acme)

	switchTenant("beta")
	opts := authOptions(t, c)
	if opts["twoFactor"] != true || opts["remember"] != true {
		t.Fatalf("beta inherited acme config: %v", opts)
	}
	_, md := c.do("GET", "/admin/api/meta", nil)
	if md["idleTimeoutSeconds"] != float64(1800) {
		t.Fatalf("beta idle: %v", md["idleTimeoutSeconds"])
	}
	beta := adminityRuntimeConfig()
	beta.PasswordReset.Enabled = false
	beta.IdleTimeout.Minutes = 9
	saveConstructorConfig(t, c, beta)
	if rec, out := c.do("POST", "/admin/api/auth/forgot-password", map[string]any{"email": "admin@localhost"}); rec.Code != http.StatusNotImplemented || errorCodeOf(out) != "password_reset_unavailable" {
		t.Fatalf("beta reset off: %d %s", rec.Code, rec.Body)
	}

	switchTenant("acme")
	opts = authOptions(t, c)
	if opts["twoFactor"] != false || opts["remember"] != false || opts["passwordReset"] != true {
		t.Fatalf("acme config after beta save: %v", opts)
	}
	if rec, out := c.do("POST", "/admin/api/profile/two-factor/enable", nil); rec.Code != http.StatusNotImplemented || errorCodeOf(out) != "two_factor_unavailable" {
		t.Fatalf("acme 2fa off: %d %s", rec.Code, rec.Body)
	}
	_, md = c.do("GET", "/admin/api/meta", nil)
	if md["idleTimeoutSeconds"] != float64(420) {
		t.Fatalf("acme idle: %v", md["idleTimeoutSeconds"])
	}

	switchTenant("beta")
	opts = authOptions(t, c)
	if opts["twoFactor"] != true || opts["remember"] != true || opts["passwordReset"] != false {
		t.Fatalf("beta config changed by acme: %v", opts)
	}
	if rec, _ := c.do("POST", "/admin/api/profile/two-factor/enable", nil); rec.Code != http.StatusOK {
		t.Fatalf("beta 2fa on: %d %s", rec.Code, rec.Body)
	}
	_, md = c.do("GET", "/admin/api/meta", nil)
	if md["idleTimeoutSeconds"] != float64(540) {
		t.Fatalf("beta idle: %v", md["idleTimeoutSeconds"])
	}
}
