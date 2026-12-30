package panel_test

import (
	"net/http"
	"testing"
)

func BenchmarkListDeals(b *testing.B) {
	c, _ := setup(b, true)
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		b.Fatalf("login: %d", code)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec, _ := c.do("GET", "/admin/api/resources/sales/deals/records?sort=title&perPage=25", nil)
		if rec.Code != http.StatusOK {
			b.Fatalf("list: %d", rec.Code)
		}
	}
}

func BenchmarkDashboard(b *testing.B) {
	c, _ := setup(b, true)
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		b.Fatalf("login: %d", code)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec, _ := c.do("GET", "/admin/api/dashboard", nil)
		if rec.Code != http.StatusOK {
			b.Fatalf("dashboard: %d", rec.Code)
		}
	}
}
