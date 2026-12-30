package panel_test

import (
	"fmt"
	"testing"
)

func TestUnreadNotificationsCountBeyondListLimit(t *testing.T) {
	c, p := setup(t, true)
	c.login("admin", "admin@123")
	for i := 0; i < 120; i++ {
		if err := p.Notify(t.Context(), "admin", fmt.Sprintf("Notice %d", i), "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Notify(t.Context(), "someone-else", "Other", "", ""); err != nil {
		t.Fatal(err)
	}
	_, out := c.do("GET", "/admin/api/notifications", nil)
	if out["unread"] != float64(120) {
		t.Fatalf("unread = %v, want 120", out["unread"])
	}
	if n := len(out["notifications"].([]any)); n != 30 {
		t.Fatalf("listed %d notifications, want 30", n)
	}
}
