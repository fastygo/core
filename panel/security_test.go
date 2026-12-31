package panel_test

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

func confirmAdmin(t *testing.T, c *client) {
	t.Helper()
	rec, body := c.send("POST", "/admin/api/auth/confirm", map[string]any{"password": "admin@123"})
	if rec.Code != http.StatusOK || body["confirmed"] != true {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body)
	}
}

func errorCode(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func TestPasswordConfirmationAndIdleTimeoutMeta(t *testing.T) {
	c, _ := setup(t, true)
	c.noConfirm = true
	c.login("admin", "admin@123")

	rec, meta := c.do("GET", "/admin/api/meta", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/api/meta: %d", rec.Code)
	}
	if sec, ok := meta["idleTimeoutSeconds"].(float64); !ok || sec <= 0 {
		t.Fatalf("expected positive idleTimeoutSeconds in meta, got %v", meta["idleTimeoutSeconds"])
	}

	rec, status := c.do("GET", "/admin/api/auth/confirm", nil)
	if rec.Code != http.StatusOK || status["confirmed"] != false {
		t.Fatalf("expected unconfirmed initially: %d %v", rec.Code, status)
	}

	rec, _ = c.do("POST", "/admin/api/auth/confirm", map[string]any{"password": "wrong"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong password, got %d", rec.Code)
	}

	confirmAdmin(t, c)

	rec, status = c.do("GET", "/admin/api/auth/confirm", nil)
	if rec.Code != http.StatusOK || status["confirmed"] != true {
		t.Fatalf("expected confirmed after verify: %d %v", rec.Code, status)
	}
}

func TestSensitiveActionsRequireRecentConfirmation(t *testing.T) {
	c, p, m := setupMeta(t)
	c.noConfirm = true
	c.login("admin", "admin@123")
	ctx := context.Background()
	applied := 0
	p.SetPIIUnflag(panel.PIIUnflag{
		Pending: func(context.Context) ([]string, error) { return []string{"sales.contacts.email"}, nil },
		Apply:   func(context.Context, panel.Session) error { applied++; return nil },
	})

	rec, bk := c.do("POST", "/admin/api/plugins/backups", nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("backup: %d %s", rec.Code, rec.Body)
	}
	backup := bk["name"].(string)

	type request struct {
		name, method, path string
		body               any
	}
	requests := []request{
		{"api key create", "POST", "/admin/api/plugins/mcp/keys", map[string]any{"name": "test"}},
		{"api key revoke", "DELETE", "/admin/api/plugins/mcp/keys/missing", nil},
		{"role put", "PUT", "/admin/api/roles/custom", map[string]any{"label": "Custom", "grants": map[string][]string{"*": {"read"}}}},
		{"role delete", "DELETE", "/admin/api/roles/custom", nil},
		{"user put", "PUT", "/admin/api/users/someone", map[string]any{"name": "Someone", "role": "viewer"}},
		{"backup restore", "POST", "/admin/api/plugins/backups/" + backup + "/restore", nil},
		{"pii unflag", "POST", "/admin/api/pii/unflag", nil},
		{"bulk delete", "POST", "/admin/api/resources/sales/contacts/bulk", map[string]any{"action": "delete", "ids": []string{"c1"}}},
		{"bulk force delete", "POST", "/admin/api/resources/sales/contacts/bulk", map[string]any{"action": "forceDelete", "ids": []string{"c1"}}},
		{"settings", "PATCH", "/admin/api/settings", map[string]any{"values": map[string]string{"site_name": "Changed"}}},
	}
	for _, r := range requests {
		rec, body := c.do(r.method, r.path, r.body)
		if rec.Code != http.StatusForbidden || errorCode(body) != "password_confirmation_required" {
			t.Errorf("%s without confirmation: %d %s", r.name, rec.Code, rec.Body)
		}
	}
	if applied != 0 {
		t.Fatal("PII was unflagged without confirmation")
	}
	if rec, _ := c.do("GET", "/admin/api/resources/sales/contacts/records/c1", nil); rec.Code != 200 {
		t.Fatalf("record changed without confirmation: %d", rec.Code)
	}

	// Reading settings and non-destructive bulk updates do not need confirmation.
	if rec, _ := c.do("GET", "/admin/api/settings", nil); rec.Code != 200 {
		t.Fatalf("read settings: %d", rec.Code)
	}
	if rec, body := c.do("POST", "/admin/api/resources/sales/contacts/bulk", map[string]any{"action": "restore", "ids": []string{"c1"}}); errorCode(body) == "password_confirmation_required" {
		t.Fatalf("bulk restore unexpectedly required confirmation: %d", rec.Code)
	}

	panel.SetTestConfirmTTL(p, 150*time.Millisecond)
	confirmAdmin(t, c)
	time.Sleep(200 * time.Millisecond)
	if rec, body := c.do("PATCH", "/admin/api/settings", map[string]any{"values": map[string]string{"site_name": "Expired"}}); rec.Code != 403 || errorCode(body) != "password_confirmation_required" {
		t.Fatalf("expired confirmation: %d %s", rec.Code, rec.Body)
	}

	panel.SetTestConfirmTTL(p, time.Minute)
	confirmAdmin(t, c)
	for _, r := range requests {
		rec, body := c.do(r.method, r.path, r.body)
		if errorCode(body) == "password_confirmation_required" || rec.Code == 401 || rec.Code == 403 || rec.Code >= 500 {
			t.Errorf("%s with confirmation: %d %s", r.name, rec.Code, rec.Body)
		}
	}
	if applied != 1 {
		t.Fatalf("PII unflag applied %d times, want 1", applied)
	}

	// A user without permission gets the ordinary authorization error.
	if err := m.PutUser(ctx, "admin", "Admin", "viewer"); err != nil {
		t.Fatal(err)
	}
	for _, r := range []request{requests[2], requests[6], requests[9]} {
		rec, body := c.do(r.method, r.path, r.body)
		if rec.Code != 403 || errorCode(body) != "forbidden" {
			t.Errorf("%s as viewer: %d %s", r.name, rec.Code, rec.Body)
		}
	}
}

func TestPasswordConfirmationRateLimit(t *testing.T) {
	c, _ := setup(t, true)
	c.noConfirm = true
	c.login("admin", "admin@123")
	for i := 0; i < 5; i++ {
		if rec, _ := c.do("POST", "/admin/api/auth/confirm", map[string]any{"password": "wrong"}); rec.Code != 401 {
			t.Fatalf("attempt %d: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	rec, body := c.do("POST", "/admin/api/auth/confirm", map[string]any{"password": "admin@123"})
	if rec.Code != 429 || errorCode(body) != "confirmation_rate_limited" || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected rate limit: %d %s", rec.Code, rec.Body)
	}
	// The limit is separate from sign-in, and a new session does not reset it.
	if code := c.login("admin", "admin@123"); code != 200 {
		t.Fatalf("sign-in affected by confirmation limit: %d", code)
	}
	if rec, _ := c.do("POST", "/admin/api/auth/confirm", map[string]any{"password": "admin@123"}); rec.Code != 429 {
		t.Fatalf("new session bypassed confirmation limit: %d", rec.Code)
	}
}

func TestPasswordConfirmationSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	c, p := setup(t, true)
	dsn := filepath.Join(t.TempDir(), "panel.db")
	if pg := testPostgresDSN(t); pg != "" {
		dsn = pg
	}
	m, err := meta.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := panel.New(panel.ForTestService(p), m, panel.ForTestConfig(p)).SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	svc := panel.ForTestService(p)
	cfg := panel.ForTestConfig(p)
	p1 := panel.New(svc, m, cfg)
	c.h = p1.Handler()
	c.noConfirm = true
	c.login("admin", "admin@123")
	confirmAdmin(t, c)

	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m2, err := meta.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Close()
	c.h = panel.New(svc, m2, cfg).Handler()

	rec, status := c.do("GET", "/admin/api/auth/confirm", nil)
	if rec.Code != 200 || status["confirmed"] != true {
		t.Fatalf("confirmation lost after restart: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := c.do("PATCH", "/admin/api/settings", map[string]any{"values": map[string]string{"site_name": "After restart"}}); rec.Code != 200 {
		t.Fatalf("settings after restart: %d %s", rec.Code, rec.Body)
	}

	// Impersonation changes identity and invalidates the previous confirmation.
	if err := m2.PutUser(ctx, "viewer", "Viewer", "viewer"); err != nil {
		t.Fatal(err)
	}
	if rec, _ := c.do("POST", "/admin/api/plugins/impersonate", map[string]any{"username": "viewer"}); rec.Code != 200 {
		t.Fatalf("impersonate: %d %s", rec.Code, rec.Body)
	}
	if rec, status := c.do("GET", "/admin/api/auth/confirm", nil); rec.Code != 200 || status["confirmed"] != false {
		t.Fatalf("confirmation carried into impersonation: %d %s", rec.Code, rec.Body)
	}

	cookie := c.cookie
	c.do("POST", "/admin/api/auth/logout", nil)
	c.cookie = cookie
	if rec, _ := c.do("GET", "/admin/api/meta", nil); rec.Code != 401 {
		t.Fatalf("logged-out session still valid: %d", rec.Code)
	}
}

func TestIdleTimeoutEnforcedByServer(t *testing.T) {
	c, p := setup(t, true)
	c.noConfirm = true
	c.login("admin", "admin@123")
	confirmAdmin(t, c)
	panel.SetTestIdleTimeout(p, 700*time.Millisecond)

	// Continued activity keeps the session alive beyond a single timeout period.
	for i := 0; i < 4; i++ {
		time.Sleep(250 * time.Millisecond)
		if rec, _ := c.do("GET", "/admin/api/meta", nil); rec.Code != 200 {
			t.Fatalf("active session expired: %d %s", rec.Code, rec.Body)
		}
	}

	time.Sleep(800 * time.Millisecond)
	if rec, _ := c.do("PATCH", "/admin/api/settings", map[string]any{"values": map[string]string{"site_name": "Idle"}}); rec.Code != 401 {
		t.Fatalf("idle session accepted: %d %s", rec.Code, rec.Body)
	}

	// The idle session was deleted and stays invalid after the timeout is relaxed or the panel restarts.
	panel.SetTestIdleTimeout(p, time.Hour)
	if rec, _ := c.do("GET", "/admin/api/auth/me", nil); rec.Code != 401 {
		t.Fatalf("idle session revived: %d", rec.Code)
	}
	restarted := panel.New(panel.ForTestService(p), panel.ForTestMeta(p), panel.ForTestConfig(p))
	c.h = restarted.Handler()
	if rec, _ := c.do("GET", "/admin/api/meta", nil); rec.Code != 401 {
		t.Fatalf("idle session revived after restart: %d", rec.Code)
	}

	if code := c.login("admin", "admin@123"); code != 200 {
		t.Fatalf("login again: %d", code)
	}
	if rec, _ := c.do("GET", "/admin/api/meta", nil); rec.Code != 200 {
		t.Fatalf("new session: %d", rec.Code)
	}
}
