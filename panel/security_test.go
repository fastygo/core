package panel_test

import (
	"net/http"
	"testing"
)

func TestPasswordConfirmationAndIdleTimeoutMeta(t *testing.T) {
	c, _ := setup(t, true)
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

	rec, okBody := c.do("POST", "/admin/api/auth/confirm", map[string]any{"password": "admin@123"})
	if rec.Code != http.StatusOK || okBody["confirmed"] != true {
		t.Fatalf("expected 200 confirmed: %d %v", rec.Code, okBody)
	}

	rec, status = c.do("GET", "/admin/api/auth/confirm", nil)
	if rec.Code != http.StatusOK || status["confirmed"] != true {
		t.Fatalf("expected confirmed after verify: %d %v", rec.Code, status)
	}
}
