package panel_test

import (
	"testing"

	"go.laravel.com/session"
)

func TestOverlapFlashAndCSRF(t *testing.T) {
	forEachOverlapStore(t, func(t *testing.T, f *overlapFixture) {
		c := f.login("admin", "admin@123")
		var beforeToken string
		f.change(c, func(s *session.Session) {
			beforeToken = s.Token()
		})

		f.overlap(c, func() {
			f.change(c, func(s *session.Session) {
				s.Flash("status", "saved")
			})
		})
		var flash any
		var token string
		f.change(c, func(s *session.Session) {
			flash = s.Get("status")
			token = s.Token()
		})
		if flash != "saved" {
			t.Fatalf("late background write dropped flash data: %v", flash)
		}
		if token == "" || token != beforeToken {
			t.Fatalf("csrf token changed across overlap: before %q after %q", beforeToken, token)
		}

		f.overlap(c, func() {
			f.change(c, func(s *session.Session) {
				s.RegenerateToken()
			})
		})
		var regenerated string
		f.change(c, func(s *session.Session) {
			regenerated = s.Token()
		})
		if regenerated == "" || regenerated == token {
			t.Fatalf("csrf token regeneration was lost: %q", regenerated)
		}
	})
}
