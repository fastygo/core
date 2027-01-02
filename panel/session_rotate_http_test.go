package panel_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/fastygo/core/panel"
)

func TestHTTPRotateWindowLogout(t *testing.T) {
	for _, loadedBefore := range []bool{true, false} {
		name := "logout loaded after destroy"
		if loadedBefore {
			name = "logout loaded before destroy"
		}
		t.Run(name, func(t *testing.T) {
			forEachOverlapStore(t, func(t *testing.T, f *overlapFixture) {
				c := f.login("admin", "admin@123")
				f.confirm(c)
				old := cloneOverlapClient(c)

				paused := make(chan struct{})
				release := make(chan struct{})
				var once sync.Once
				var pauses sync.Once
				hook := func(phase, oldID, newID string) {
					if phase != "after-destroy" {
						return
					}
					first := false
					pauses.Do(func() { first = true })
					if !first {
						return
					}
					once.Do(func() { close(paused) })
					select {
					case <-release:
					case <-time.After(15 * time.Second):
					}
				}
				panel.SessionRotateTestHook.Store(&hook)
				t.Cleanup(func() { panel.SessionRotateTestHook.Store(nil) })

				var finishLogout func()
				if loadedBefore {
					finishLogout = holdLogout(t, f, c)
				}

				regenDone := make(chan *httptest.ResponseRecorder, 1)
				go func() {
					cp := cloneOverlapClient(c)
					req := httptest.NewRequest(http.MethodPost, "/admin/api/profile/password", bytes.NewReader(mustJSON(map[string]string{"currentPassword": "admin@123", "newPassword": "profile-pass-456"})))
					req.Header.Set("Content-Type", "application/json")
					for _, ck := range cp.cookies {
						req.AddCookie(ck)
					}
					if cp.csrf != "" {
						req.Header.Set("X-CSRF-Token", cp.csrf)
					}
					rec := httptest.NewRecorder()
					f.h.ServeHTTP(rec, req)
					regenDone <- rec
				}()

				select {
				case <-paused:
				case rec := <-regenDone:
					t.Fatalf("regeneration finished before destroy pause: %d %s", rec.Code, rec.Body)
				case <-time.After(10 * time.Second):
					t.Fatal("regeneration did not pause after destroy")
				}

				if !loadedBefore {
					rec, _ := c.send(http.MethodPost, "/admin/api/auth/logout", nil)
					if rec.Code != http.StatusOK {
						t.Fatalf("logout: %d %s", rec.Code, rec.Body)
					}
				} else {
					finishLogout()
				}
				close(release)

				var regen *httptest.ResponseRecorder
				select {
				case regen = <-regenDone:
				case <-time.After(10 * time.Second):
					t.Fatal("regeneration did not finish")
				}

				f.assertEnded(old)
				f.assertGuest()
				for _, ck := range regen.Result().Cookies() {
					if ck.Name != "laravel_session" || ck.Value == "" || ck.MaxAge < 0 {
						continue
					}
					replay := &client{t: t, h: f.h, cookies: map[string]*http.Cookie{ck.Name: ck}, cookie: ck}
					me, _ := replay.send(http.MethodGet, "/admin/api/auth/me", nil)
					if me.Code != http.StatusUnauthorized {
						t.Fatalf("late regeneration Set-Cookie restored the session: %d %s", me.Code, me.Body)
					}
				}
			})
		})
	}
}

func holdLogout(t *testing.T, f *overlapFixture, c *client) func() {
	t.Helper()
	g := &overlapGate{started: make(chan struct{}), release: make(chan struct{}), done: make(chan *httptest.ResponseRecorder, 1)}
	key := "logout-" + time.Now().Format("150405.000000000")
	f.gates.Store(key, g)
	cp := cloneOverlapClient(c)
	req := httptest.NewRequest(http.MethodPost, "/admin/api/auth/logout", nil)
	req.Header.Set("X-Test-Hold", key)
	for _, ck := range cp.cookies {
		req.AddCookie(ck)
	}
	if cp.csrf != "" {
		req.Header.Set("X-CSRF-Token", cp.csrf)
	}
	go func() {
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, req)
		g.done <- rec
	}()
	select {
	case <-g.started:
	case <-time.After(10 * time.Second):
		t.Fatal("logout did not reach the pre-save gate")
	}
	return func() {
		g.once.Do(func() { close(g.release) })
		select {
		case rec := <-g.done:
			if rec.Code != http.StatusOK {
				t.Fatalf("logout: %d %s", rec.Code, rec.Body)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("logout did not finish")
		}
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
