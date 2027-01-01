package panel_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	authconfig "github.com/fastygo/auth/config"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

type tenantSocialFixture struct {
	t    *testing.T
	m    *meta.Store
	cfg  panel.Config
	c    *client
	p    *panel.Panel
	env  *testAuthEnv
	a, b *fakeOAuth
}

func newTenantSocialFixture(t *testing.T) *tenantSocialFixture {
	t.Helper()
	t.Setenv("FASTYGO_AUTH_SOCIAL_TEST_IDP_ID", "test-client")
	t.Setenv("FASTYGO_AUTH_SOCIAL_TEST_IDP_SECRET", "test-secret")
	f := &tenantSocialFixture{t: t, m: openMeta(t, ":memory:"), a: newFakeOAuth(t), b: newFakeOAuth(t)}
	f.cfg = panel.Config{
		Dev: true,
		Tenancy: &panel.Tenancy{
			Of: func(context.Context, meta.Session) []panel.Tenant {
				return []panel.Tenant{{ID: meta.DefaultTenant, Name: "Acme"}, {ID: "beta", Name: "Beta"}, {ID: "gamma", Name: "Gamma"}}
			},
		},
	}
	return f
}

// tenantProvider is a provider whose credentials use the tenant namespace.
func (f *tenantSocialFixture) tenantProvider(idp *fakeOAuth, name string) authconfig.SocialProvider {
	p := idp.provider(name)
	p.ClientIDEnv = "FASTYGO_AUTH_SOCIAL_TEST_IDP_ID"
	p.ClientSecretEnv = "FASTYGO_AUTH_SOCIAL_TEST_IDP_SECRET"
	return p
}

func (f *tenantSocialFixture) saved(tenant string, link bool, providers ...authconfig.SocialProvider) {
	f.t.Helper()
	cfg := adminityRuntimeConfig()
	cfg.Social.Providers = providers
	cfg.Social.LinkByVerifiedEmail = link
	data, err := authconfig.Marshal(cfg)
	if err != nil {
		// Legacy saved configurations predate the current validation rules.
		data, err = json.Marshal(cfg)
		if err != nil {
			f.t.Fatal(err)
		}
	}
	if err := f.m.PutAppSettings(context.Background(), tenant, map[string]string{"auth.constructor.config": string(data)}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *tenantSocialFixture) start() {
	f.t.Helper()
	if f.env == nil {
		f.c, f.p, f.env = newTestPanel(f.t, nil, f.m, f.cfg)
	} else {
		cfg := f.cfg
		cfg.Users = f.env.users
		cfg.Tokens = f.env.tokens
		f.p = panel.New(nil, f.m, cfg)
		f.c = &client{t: f.t, h: mountTestPanel(f.t, f.p, f.env)}
	}
}

func (f *tenantSocialFixture) login() {
	f.t.Helper()
	if code := f.c.login("admin", "admin@123"); code != http.StatusOK {
		f.t.Fatalf("login: %d", code)
	}
}

func tenantSwitch(t *testing.T, c *client, id string) {
	t.Helper()
	if rec, _ := c.do("POST", "/admin/api/tenant", map[string]string{"id": id}); rec.Code != http.StatusOK {
		t.Fatalf("switch to %s: %d %s", id, rec.Code, rec.Body)
	}
}

func expectSocialButtons(t *testing.T, c *client, want ...string) {
	t.Helper()
	rec, out := c.do("GET", "/admin/api/auth/options", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("options: %d %s", rec.Code, rec.Body)
	}
	var got []string
	list, _ := out["social"].([]any)
	for _, item := range list {
		got = append(got, fmt.Sprint(item.(map[string]any)["name"]))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("social providers = %v, want %v; %s", got, want, rec.Body)
	}
}

func startTenantConnect(t *testing.T, c *client, idp *fakeOAuth, provider string) string {
	t.Helper()
	rec, out := c.do("POST", "/admin/api/profile/social/"+provider+"/connect", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("connect %s: %d %s", provider, rec.Code, rec.Body)
	}
	location, _ := out["url"].(string)
	return idp.authorize(t, location)
}

func builtinTenantProvider(name string) authconfig.SocialProvider {
	return authconfig.SocialProvider{Name: name, Kind: "builtin", ClientIDEnv: "FASTYGO_AUTH_SOCIAL_TEST_IDP_ID", ClientSecretEnv: "FASTYGO_AUTH_SOCIAL_TEST_IDP_SECRET", Scopes: []string{}}
}

func TestTenantSocialProvidersAreIsolated(t *testing.T) {
	f := newTenantSocialFixture(t)
	alpha := f.tenantProvider(f.a, "alpha")
	beta := f.tenantProvider(f.b, "beta")
	beta.RedirectURL = "http://example.com/admin/api/auth/social/beta/callback"
	f.saved(meta.DefaultTenant, false, alpha)
	f.saved("beta", false, beta)
	f.start()
	f.login()

	expectSocialButtons(t, f.c, "alpha")
	rec, _ := f.c.do("POST", "/admin/api/profile/social/beta/connect", nil)
	if rec.Code == http.StatusOK {
		t.Fatalf("default tenant used beta provider: %d %s", rec.Code, rec.Body)
	}
	tenantSwitch(t, f.c, "beta")
	expectSocialButtons(t, f.c, "beta")
	rec, _ = f.c.do("POST", "/admin/api/profile/social/alpha/connect", nil)
	if rec.Code == http.StatusOK {
		t.Fatalf("beta tenant used alpha provider: %d %s", rec.Code, rec.Body)
	}

	// A tenant without a saved configuration does not inherit the startup union.
	tenantSwitch(t, f.c, "gamma")
	expectSocialButtons(t, f.c)

	// Built-in providers added after startup work immediately.
	cfg := adminityRuntimeConfig()
	cfg.Social.Providers = []authconfig.SocialProvider{builtinTenantProvider("google")}
	saveConstructorConfig(t, f.c, cfg)
	expectSocialButtons(t, f.c, "google")
	rec, _ = f.c.send("GET", "/auth/google/callback?code=bad&state=wrong", nil)
	expectLocation(t, rec, "/admin/login?socialError=social_invalid_state")

	tenantSwitch(t, f.c, meta.DefaultTenant)
	cfg = adminityRuntimeConfig()
	cfg.Social.Providers = []authconfig.SocialProvider{builtinTenantProvider("github")}
	_, out := f.c.do("PUT", "/admin/api/auth-constructor", cfg)
	if out["stored"] != true {
		t.Fatalf("save: %v", out)
	}
	expectSocialButtons(t, f.c, "github")
	tenantSwitch(t, f.c, "beta")
	expectSocialButtons(t, f.c, "beta")
	cb := startTenantConnect(t, f.c, f.b, "beta")
	if !strings.HasPrefix(cb, "/admin/api/auth/social/beta/callback?") {
		t.Fatalf("callback: %s", cb)
	}
	rec, _ = f.c.send("GET", cb, nil)
	expectLocation(t, rec, "/admin/profile?socialLinked=1")
	expectLinked(t, f.c, "beta")
}

func TestTenantSocialCrossTenantCallbackRejected(t *testing.T) {
	f := newTenantSocialFixture(t)
	p := f.tenantProvider(f.a, "shared")
	p.RedirectURL = "http://example.com/admin/api/auth/social/shared/callback"
	// Identical configurations ensure that only the tenant binding distinguishes
	// the two tenants, which share one Host.
	f.saved(meta.DefaultTenant, false, p)
	f.saved("beta", false, p)
	f.start()
	f.login()

	cb := startTenantConnect(t, f.c, f.a, "shared")
	tenantSwitch(t, f.c, "beta")
	rec, _ := f.c.send("GET", cb, nil)
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "socialError=social_invalid_state") {
		t.Fatalf("cross-tenant callback: %d location=%q body=%s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	if f.a.exchanges != 0 {
		t.Fatalf("cross-tenant callback exchanged the code %d times", f.a.exchanges)
	}
	expectLinked(t, f.c, "")

	cb = startTenantConnect(t, f.c, f.a, "shared")
	rec, _ = f.c.send("GET", cb, nil)
	expectLocation(t, rec, "/admin/profile?socialLinked=1")
	expectLinked(t, f.c, "shared")
}

func TestTenantSocialLinkByVerifiedEmail(t *testing.T) {
	f := newTenantSocialFixture(t)
	p := f.tenantProvider(f.a, "shared")
	static := adminityRuntimeConfig()
	static.Social.Providers = []authconfig.SocialProvider{p}
	static.Social.LinkByVerifiedEmail = true
	var err error
	f.cfg.Social, err = panel.NewSocialAuth(static, func(k string) string {
		return map[string]string{"FASTYGO_AUTH_SOCIAL_TEST_IDP_ID": "test-client", "FASTYGO_AUTH_SOCIAL_TEST_IDP_SECRET": "test-secret"}[k]
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	// The process environment has no matching credentials: the panel must use
	// the lookup supplied to NewSocialAuth.
	t.Setenv("FASTYGO_AUTH_SOCIAL_TEST_IDP_ID", "")
	t.Setenv("FASTYGO_AUTH_SOCIAL_TEST_IDP_SECRET", "")
	f.start()

	f.login()
	_, out := f.c.do("GET", "/admin/api/auth-constructor", nil)
	got, _ := out["config"].(map[string]any)
	social, _ := got["social"].(map[string]any)
	if social["linkByVerifiedEmail"] != false {
		t.Fatalf("default linking must be off: %v", out)
	}

	login := func(tenant, suffix, want string) {
		t.Helper()
		email := suffix + "@example.com"
		if _, err := f.env.users.CreateUser(context.Background(), email, suffix, "admin", "other-pass-123"); err != nil {
			t.Fatal(err)
		}
		f.a.set("link-"+suffix, email)
		c := &client{t: t, h: f.c.h}
		if tenant != meta.DefaultTenant {
			// Only a signed-in session can select another tenant.
			if code := c.login(suffix, "other-pass-123"); code != http.StatusOK {
				t.Fatalf("login: %d", code)
			}
			tenantSwitch(t, c, tenant)
		}
		rec, _ := c.send("GET", "/admin/api/auth/social/shared/redirect", nil)
		rec, _ = c.send("GET", f.a.authorize(t, expectLocation(t, rec, "")), nil)
		expectLocation(t, rec, want)
		users, err := f.env.users.ListUsers(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range users {
			if u.Email == email {
				linked := u.ExternalID != nil && *u.ExternalID != ""
				if linked != (want == "/admin/") {
					t.Fatalf("%s linked=%v after %s: %+v", suffix, linked, tenant, u)
				}
			}
		}
	}
	rejected := "/admin/login?socialError=social_email_taken"
	login(meta.DefaultTenant, "unsaved", rejected)

	save := func(tenant string, link bool) {
		t.Helper()
		tenantSwitch(t, f.c, tenant)
		cfg := adminityRuntimeConfig()
		cfg.Social.Providers = []authconfig.SocialProvider{p}
		cfg.Social.LinkByVerifiedEmail = link
		saveConstructorConfig(t, f.c, cfg)
	}
	save("beta", true)
	login(meta.DefaultTenant, "stilloff", rejected)
	login("beta", "betaon", "/admin/")

	save("beta", false)
	save(meta.DefaultTenant, true)
	login("beta", "betaoff", rejected)
	login(meta.DefaultTenant, "defaulton", "/admin/")
}

func TestTenantSocialCustomOIDCRequiresRestart(t *testing.T) {
	f := newTenantSocialFixture(t)
	base := f.tenantProvider(f.a, "static")
	static := adminityRuntimeConfig()
	static.Social.Providers = []authconfig.SocialProvider{base}
	var err error
	f.cfg.Social, err = panel.NewSocialAuth(static, func(k string) string {
		return map[string]string{"FASTYGO_AUTH_SOCIAL_TEST_IDP_ID": "test-client", "FASTYGO_AUTH_SOCIAL_TEST_IDP_SECRET": "test-secret"}[k]
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	f.start()
	f.login()
	expectSocialButtons(t, f.c, "static")

	tenantSwitch(t, f.c, "beta")
	p := f.tenantProvider(f.b, "custom")
	cfg := adminityRuntimeConfig()
	cfg.Social.Providers = []authconfig.SocialProvider{p}
	check := func(c *client, method, path string, body any, want string) {
		t.Helper()
		rec, out := c.do(method, path, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		list, ok := out["restartRequired"].([]any)
		if !ok {
			t.Fatalf("%s %s has no restartRequired: %s", method, path, rec.Body)
		}
		var got []string
		for _, v := range list {
			got = append(got, fmt.Sprint(v))
		}
		if strings.Join(got, ",") != want {
			t.Fatalf("%s %s restartRequired=%v, want %q", method, path, got, want)
		}
	}
	check(f.c, "POST", "/admin/api/auth-constructor/validate", cfg, "custom")
	check(f.c, "PUT", "/admin/api/auth-constructor", cfg, "custom")
	check(f.c, "GET", "/admin/api/auth-constructor", nil, "custom")
	expectSocialButtons(t, f.c)
	rec, _ := f.c.do("POST", "/admin/api/profile/social/custom/connect", nil)
	if rec.Code == http.StatusOK {
		t.Fatalf("unregistered provider started a connection: %s", rec.Body)
	}

	// Hosts that register with Laravel before creating the panel can load the
	// same union directly from metadata.
	union, err := panel.TenantSocialAuth(context.Background(), f.cfg.Social, f.m, true)
	if err != nil || !union.Enabled() {
		t.Fatalf("startup union: %v", err)
	}

	f.start()
	f.login()
	expectSocialButtons(t, f.c, "static")
	tenantSwitch(t, f.c, "beta")
	expectSocialButtons(t, f.c, "custom")
	check(f.c, "GET", "/admin/api/auth-constructor", nil, "")

	cb := startTenantConnect(t, f.c, f.b, "custom")
	if !strings.HasPrefix(cb, "/auth/custom/callback?") {
		t.Fatalf("callback: %s", cb)
	}
	rec, _ = f.c.send("GET", cb, nil)
	expectLocation(t, rec, "/admin/profile?socialLinked=1")

	// Changing credentials or the redirect to the always-mounted panel route
	// does not need a restart; changing endpoints does.
	p.RedirectURL = "http://example.com/admin/api/auth/social/custom/callback"
	cfg.Social.Providers = []authconfig.SocialProvider{p}
	check(f.c, "POST", "/admin/api/auth-constructor/validate", cfg, "")
	p.TokenURL = f.a.srv.URL + "/token"
	cfg.Social.Providers = []authconfig.SocialProvider{p}
	check(f.c, "POST", "/admin/api/auth-constructor/validate", cfg, "custom")
	saveConstructorConfig(t, f.c, cfg)
	expectSocialButtons(t, f.c)
}

func TestTenantSocialMissingCredentialsDoNotStopStartup(t *testing.T) {
	f := newTenantSocialFixture(t)
	missing := f.tenantProvider(f.a, "aaa")
	missing.ClientSecretEnv = "FASTYGO_AUTH_SOCIAL_TEST_MISSING_SECRET"
	t.Setenv("FASTYGO_AUTH_SOCIAL_TEST_MISSING_SECRET", "")
	f.saved(meta.DefaultTenant, false, missing)
	f.saved("beta", false, f.tenantProvider(f.b, "beta"))
	f.start()
	f.login()
	tenantSwitch(t, f.c, "beta")
	expectSocialButtons(t, f.c, "beta")
	cb := startTenantConnect(t, f.c, f.b, "beta")
	rec, _ := f.c.send("GET", cb, nil)
	expectLocation(t, rec, "/admin/profile?socialLinked=1")
}
