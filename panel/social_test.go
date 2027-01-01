package panel_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	authconfig "github.com/fastygo/auth/config"

	"go.laravel.com/config"

	"github.com/fastygo/core/panel"
)

type fakeOAuth struct {
	mu        sync.Mutex
	srv       *httptest.Server
	sub       string
	email     string
	challenge map[string]string
	codes     map[string]string
	seq       int
	exchanges int
}

func newFakeOAuth(t *testing.T) *fakeOAuth {
	t.Helper()
	f := &fakeOAuth{sub: "fake-1", email: "fake@example.com", challenge: map[string]string{}, codes: map[string]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			_ = r.ParseForm()
			sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			code := r.PostForm.Get("code")
			challenge, ok := f.codes[code]
			delete(f.codes, code)
			if r.Method != http.MethodPost || !ok ||
				r.PostForm.Get("client_id") != "test-client" || r.PostForm.Get("client_secret") != "test-secret" ||
				base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte("{\"error\":\"invalid_grant\"}"))
				return
			}
			f.exchanges++
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-1", "token_type": "Bearer", "expires_in": 3600})
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer access-1" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sub": f.sub, "name": "Fake User", "email": f.email, "email_verified": true})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeOAuth) set(sub, email string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sub, f.email = sub, email
}

// authorize turns the provider authorization URL into the callback path.
func (f *fakeOAuth) authorize(t *testing.T, location string) string {
	t.Helper()
	u, err := url.Parse(location)
	if err != nil || u.Host != f.srv.Listener.Addr().String() || u.Path != "/authorize" {
		t.Fatalf("authorization URL: %q (%v)", location, err)
	}
	q := u.Query()
	if q.Get("state") == "" || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("authorization query: %s", u.RawQuery)
	}
	f.mu.Lock()
	f.seq++
	code := fmt.Sprintf("code-%d", f.seq)
	f.codes[code] = q.Get("code_challenge")
	f.mu.Unlock()
	cb, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || cb.Path == "" {
		t.Fatalf("redirect_uri: %q (%v)", q.Get("redirect_uri"), err)
	}
	return cb.Path + "?" + url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
}

func (f *fakeOAuth) provider(name string) authconfig.SocialProvider {
	return authconfig.SocialProvider{
		Name: name, Kind: "oidc", Scopes: []string{"openid", "email", "profile"},
		ClientIDEnv: "FASTYGO_AUTH_SOCIAL_TEST_IDP_ID", ClientSecretEnv: "FASTYGO_AUTH_SOCIAL_TEST_IDP_SECRET",
		AuthorizeURL: f.srv.URL + "/authorize", TokenURL: f.srv.URL + "/token", UserinfoURL: f.srv.URL + "/userinfo",
	}
}

func socialFixture(t *testing.T, custom bool) (*client, *testAuthEnv, *fakeOAuth) {
	t.Helper()
	t.Setenv("FASTYGO_AUTH_SOCIAL_TEST_IDP_ID", "test-client")
	t.Setenv("FASTYGO_AUTH_SOCIAL_TEST_IDP_SECRET", "test-secret")
	f := newFakeOAuth(t)
	p := f.provider("authfly")
	if custom {
		p.RedirectURL = "http://example.com/admin/custom-social/callback"
	}
	data, _ := json.Marshal(map[string]any{
		"version": 1,
		"social": map[string]any{
			"providers":           []authconfig.SocialProvider{p, f.provider("second")},
			"linkByVerifiedEmail": true,
		},
	})
	path := filepath.Join(t.TempDir(), "auth.config.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := panel.LoadSocialAuth(path, os.Getenv, true)
	if err != nil {
		t.Fatal(err)
	}
	c, _, env := newTestPanel(t, nil, openMeta(t, ":memory:"), panel.Config{Dev: true, Social: s})
	return c, env, f
}

func expectLocation(t *testing.T, rec *httptest.ResponseRecorder, want string) string {
	t.Helper()
	got := rec.Header().Get("Location")
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("location %q: %v", got, err)
	}
	if strings.HasPrefix(want, "/admin") {
		if u.Host != "" {
			t.Fatalf("expected panel redirect %s, got %d %s %s", want, rec.Code, got, rec.Body)
		}
		got = u.RequestURI()
	}
	if rec.Code != http.StatusFound || (want != "" && got != want) {
		t.Fatalf("expected redirect to %q, got %d location=%q body=%s", want, rec.Code, got, rec.Body)
	}
	return rec.Header().Get("Location")
}

func socialLogin(t *testing.T, c *client, f *fakeOAuth, want string) {
	t.Helper()
	rec, _ := c.send("GET", "/admin/api/auth/social/authfly/redirect", nil)
	cb := f.authorize(t, expectLocation(t, rec, ""))
	rec, _ = c.send("GET", cb, nil)
	expectLocation(t, rec, want)
}

func socialConnect(t *testing.T, c *client, f *fakeOAuth, provider, want string) {
	t.Helper()
	rec, out := c.do("POST", "/admin/api/profile/social/"+provider+"/connect", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("connect %s: %d %s", provider, rec.Code, rec.Body)
	}
	location, _ := out["url"].(string)
	rec, _ = c.send("GET", f.authorize(t, location), nil)
	expectLocation(t, rec, want)
}

func refreshMe(c *client) int {
	rec, out := c.do("GET", "/admin/api/auth/me", nil)
	if s, ok := out["csrf"].(string); ok {
		c.csrf = s
	}
	return rec.Code
}

func expectLinked(t *testing.T, c *client, want string) {
	t.Helper()
	rec, out := c.do("GET", "/admin/api/profile/social", nil)
	if rec.Code != http.StatusOK || out["linked"] != want {
		t.Fatalf("social status: %d %s, want linked=%q", rec.Code, rec.Body, want)
	}
}

func socialErrorCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func TestSocialUnknownUserRejected(t *testing.T) {
	c, env, f := socialFixture(t, false)
	socialLogin(t, c, f, "/admin/login?socialError=social_registration_disabled")
	if code := refreshMe(c); code != http.StatusUnauthorized {
		t.Fatalf("unknown user is signed in: %d", code)
	}

	// A matching verified email must not link the account automatically, even
	// though the configuration file enables email linking.
	f.set("fake-2", "admin@localhost")
	socialLogin(t, c, f, "/admin/login?socialError=social_email_taken")
	if code := refreshMe(c); code != http.StatusUnauthorized {
		t.Fatalf("email match signed in: %d", code)
	}
	users, err := env.users.ListUsers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 || (users[0].Provider != "local" && users[0].Provider != "") || users[0].ExternalID != nil {
		t.Fatalf("users changed: %+v", users)
	}

	rec, _ := c.send("GET", "/admin/api/auth/social/authfly/redirect", nil)
	cb := f.authorize(t, expectLocation(t, rec, ""))
	u, _ := url.Parse(cb)
	rec, _ = c.send("GET", u.Path+"?code=bad&state=wrong", nil)
	expectLocation(t, rec, "/admin/login?socialError=social_invalid_state")

	rec, _ = c.send("GET", "/admin/api/auth/social/unknown/redirect", nil)
	expectLocation(t, rec, "/admin/login?socialError=social_not_configured")
}

func TestSocialLinkLoginUnlink(t *testing.T) {
	for _, custom := range []bool{false, true} {
		t.Run(fmt.Sprintf("custom=%v", custom), func(t *testing.T) {
			c, env, f := socialFixture(t, custom)
			rec, out := c.do("GET", "/admin/api/auth/options", nil)
			list, _ := out["social"].([]any)
			if rec.Code != http.StatusOK || len(list) != 2 {
				t.Fatalf("options: %d %s", rec.Code, rec.Body)
			}
			for _, secret := range []string{"test-secret", "test-client", "FASTYGO_AUTH_SOCIAL_TEST_IDP_SECRET"} {
				if strings.Contains(rec.Body.String(), secret) {
					t.Fatalf("options expose %s: %s", secret, rec.Body)
				}
			}

			rec, _ = c.send("POST", "/admin/api/profile/social/authfly/connect", nil)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("guest connect: %d %s", rec.Code, rec.Body)
			}
			if code := c.login("admin", "admin@123"); code != http.StatusOK {
				t.Fatalf("login: %d", code)
			}
			expectLinked(t, c, "")
			rec, out = c.send("POST", "/admin/api/profile/social/authfly/connect", nil)
			if rec.Code != http.StatusForbidden || socialErrorCode(out) != "password_confirmation_required" {
				t.Fatalf("connect without confirmation: %d %s", rec.Code, rec.Body)
			}
			socialConnect(t, c, f, "authfly", "/admin/profile?socialLinked=1")
			expectLinked(t, c, "authfly")

			rec, out = c.do("POST", "/admin/api/profile/social/second/connect", nil)
			if rec.Code != http.StatusConflict || socialErrorCode(out) != "social_already_linked" {
				t.Fatalf("second provider: %d %s", rec.Code, rec.Body)
			}

			// Another user cannot take the same external identity.
			ctx := context.Background()
			if _, err := env.users.CreateUser(ctx, "other@example.com", "other", "admin", "other-pass-123"); err != nil {
				t.Fatal(err)
			}
			other := &client{t: t, h: c.h}
			if code := other.login("other", "other-pass-123"); code != http.StatusOK {
				t.Fatalf("other login: %d", code)
			}
			socialConnect(t, other, f, "authfly", "/admin/profile?socialError=social_identity_in_use")
			expectLinked(t, other, "")

			c.do("POST", "/admin/api/auth/logout", nil)
			if code := refreshMe(c); code != http.StatusUnauthorized {
				t.Fatalf("logout: %d", code)
			}
			socialLogin(t, c, f, "/admin/")
			if code := refreshMe(c); code != http.StatusOK {
				t.Fatalf("social login: %d", code)
			}
			expectLinked(t, c, "authfly")

			// Social sign-in does not count as password confirmation.
			rec, out = c.send("POST", "/admin/api/profile/social/disconnect", nil)
			if rec.Code != http.StatusForbidden || socialErrorCode(out) != "password_confirmation_required" {
				t.Fatalf("disconnect without confirmation: %d %s", rec.Code, rec.Body)
			}

			var hash string
			if err := env.db.QueryRow("SELECT password_hash FROM users WHERE email = ?", "admin@localhost").Scan(&hash); err != nil {
				t.Fatal(err)
			}
			if _, err := env.db.Exec("UPDATE users SET password_hash = NULL WHERE email = ?", "admin@localhost"); err != nil {
				t.Fatal(err)
			}
			// A changed password invalidates existing sessions; sign in again.
			socialLogin(t, c, f, "/admin/")
			if code := refreshMe(c); code != http.StatusOK {
				t.Fatalf("social login after password change: %d", code)
			}
			rec, out = c.send("POST", "/admin/api/profile/social/disconnect", nil)
			if rec.Code != http.StatusConflict || socialErrorCode(out) != "social_unlink_no_password" {
				t.Fatalf("disconnect without password: %d %s", rec.Code, rec.Body)
			}
			expectLinked(t, c, "authfly")
			if _, err := env.db.Exec("UPDATE users SET password_hash = ? WHERE email = ?", hash, "admin@localhost"); err != nil {
				t.Fatal(err)
			}
			// A changed password invalidates existing sessions; sign in again.
			socialLogin(t, c, f, "/admin/")
			if code := refreshMe(c); code != http.StatusOK {
				t.Fatalf("social login after password change: %d", code)
			}
			c.user, c.pass = "admin", "admin@123"

			rec, _ = c.do("POST", "/admin/api/profile/social/disconnect", nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("disconnect: %d %s", rec.Code, rec.Body)
			}
			expectLinked(t, c, "")
			c.do("POST", "/admin/api/auth/logout", nil)
			f.set("fake-1", "fake@example.com")
			socialLogin(t, c, f, "/admin/login?socialError=social_registration_disabled")
			if code := refreshMe(c); code != http.StatusUnauthorized {
				t.Fatalf("signed in after unlink: %d", code)
			}
		})
	}
}

func TestSocialTwoFactor(t *testing.T) {
	c, _, f := socialFixture(t, false)
	if code := c.login("admin", "admin@123"); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	socialConnect(t, c, f, "authfly", "/admin/profile?socialLinked=1")
	rec, out := c.do("POST", "/admin/api/profile/two-factor/enable", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable 2fa: %d %s", rec.Code, rec.Body)
	}
	secret, _ := out["secret"].(string)
	rec, _ = c.do("POST", "/admin/api/profile/two-factor/confirm", map[string]string{
		"code": testTOTP(t, secret, time.Now().Add(-30*time.Second)),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm 2fa: %d %s", rec.Code, rec.Body)
	}
	c.do("POST", "/admin/api/auth/logout", nil)
	socialLogin(t, c, f, "/admin/two-factor-challenge")
	if code := refreshMe(c); code != http.StatusUnauthorized {
		t.Fatalf("signed in before two-factor challenge: %d", code)
	}
	rec, _ = c.do("POST", "/admin/api/auth/two-factor-challenge", map[string]string{"code": "000000"})
	if rec.Code == http.StatusOK {
		t.Fatal("invalid two-factor code accepted")
	}
	if code := refreshMe(c); code != http.StatusUnauthorized {
		t.Fatalf("signed in after invalid code: %d", code)
	}
	rec, _ = c.do("POST", "/admin/api/auth/two-factor-challenge", map[string]string{"code": testTOTP(t, secret, time.Now())})
	if rec.Code != http.StatusOK {
		t.Fatalf("two-factor challenge: %d %s", rec.Code, rec.Body)
	}
	if code := refreshMe(c); code != http.StatusOK {
		t.Fatalf("not signed in after challenge: %d", code)
	}
}

func TestSocialDisabledByDefault(t *testing.T) {
	c, _, _ := newTestPanel(t, nil, openMeta(t, ":memory:"), panel.Config{Dev: true})
	rec, out := c.do("GET", "/admin/api/auth/options", nil)
	list, ok := out["social"].([]any)
	if rec.Code != http.StatusOK || !ok || len(list) != 0 {
		t.Fatalf("options without providers: %d %s", rec.Code, rec.Body)
	}
	rec, _ = c.send("GET", "/admin/api/auth/social/google/redirect", nil)
	expectLocation(t, rec, "/admin/login?socialError=social_not_configured")
}

func TestSocialProviderConfiguration(t *testing.T) {
	cfg := authconfig.Config{Version: 1}
	cfg.Social.Providers = []authconfig.SocialProvider{
		{Name: "google", Kind: "builtin", ClientIDEnv: "FASTYGO_AUTH_SOCIAL_GOOGLE_ID", ClientSecretEnv: "FASTYGO_AUTH_SOCIAL_GOOGLE_SECRET"},
	}
	values := map[string]string{}
	s, err := panel.NewSocialAuth(cfg, func(k string) string { return values[k] })
	if err != nil || !s.Enabled() {
		t.Fatalf("build: %v", err)
	}
	var framework config.Social
	if err := s.ApplyBuiltin(&framework); err == nil {
		t.Fatal("expected missing environment variables to fail")
	}
	values["FASTYGO_AUTH_SOCIAL_GOOGLE_ID"] = "id"
	values["FASTYGO_AUTH_SOCIAL_GOOGLE_SECRET"] = "secret"
	if err := s.ApplyBuiltin(&framework); err != nil {
		t.Fatal(err)
	}
	if framework.Google == nil || framework.Google.ClientID != "id" || framework.Google.ClientSecret != "secret" {
		t.Fatalf("builtin client: %+v", framework.Google)
	}

	cfg.Social.Providers[0].ClientSecretEnv = "not a valid name"
	if _, err := panel.NewSocialAuth(cfg, nil); err == nil {
		t.Fatal("literal secret accepted")
	}
	path := filepath.Join(t.TempDir(), "auth.config.json")
	if err := os.WriteFile(path, []byte("{\"version\":1,\"social\":{\"providers\":[{\"name\":\"google\",\"clientSecret\":\"literal\"}]}}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := panel.LoadSocialAuth(path, nil); err == nil {
		t.Fatal("unknown credential key accepted")
	}
}
