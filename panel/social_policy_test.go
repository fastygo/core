package panel_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	authconfig "github.com/fastygo/auth/config"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

func TestTenantSocialPolicyRejectsUnsafeConfiguration(t *testing.T) {
	f := newTenantSocialFixture(t)
	t.Setenv("DATABASE_URL", "private-database")
	t.Setenv("APP_KEY", "private-key")
	f.start()
	f.login()

	send := func(p authconfig.SocialProvider, wantFields ...string) {
		t.Helper()
		cfg := adminityRuntimeConfig()
		cfg.Social.Providers = []authconfig.SocialProvider{p}
		for _, rt := range []struct{ method, path string }{
			{"POST", "/admin/api/auth-constructor/validate"},
			{"PUT", "/admin/api/auth-constructor"},
		} {
			rec, out := f.c.do(rt.method, rt.path, cfg)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("%s %s: %d %s", rt.method, rt.path, rec.Code, rec.Body)
			}
			e, _ := out["error"].(map[string]any)
			fields, _ := e["fields"].(map[string]any)
			codes, _ := e["fieldCodes"].(map[string]any)
			for _, field := range wantFields {
				key := "social.providers.0." + field
				if fields[key] == nil || codes[key] == nil {
					t.Fatalf("%s %s missing field %s: %s", rt.method, rt.path, key, rec.Body)
				}
			}
		}
	}
	for _, name := range []string{"DATABASE_URL", "APP_KEY", "FASTYGO_AUTH_SOCIAL_", "FASTYGO_AUTH_SOCIAL_bad-name"} {
		p := f.tenantProvider(f.a, "custom")
		p.ClientSecretEnv = name
		send(p, "clientSecretEnv")
		p = f.tenantProvider(f.a, "custom")
		p.ClientIDEnv = name
		send(p, "clientIdEnv")
	}
	for _, endpoint := range []string{"http://idp.example.com/x", "http://localhost.example.com/x", "https://user:pass@idp.example.com/x"} {
		p := f.tenantProvider(f.a, "custom")
		p.AuthorizeURL = endpoint
		send(p, "authorizeUrl")
		p = f.tenantProvider(f.a, "custom")
		p.TokenURL = endpoint
		send(p, "tokenUrl")
		p = f.tenantProvider(f.a, "custom")
		p.UserinfoURL = endpoint
		send(p, "userinfoUrl")
	}
	saved, err := f.m.AppSettings(context.Background(), meta.DefaultTenant)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := saved["auth.constructor.config"]; ok {
		t.Fatal("rejected configuration was saved")
	}

	// HTTPS and, in development, loopback HTTP are allowed with tenant credentials.
	p := f.tenantProvider(f.a, "custom")
	secure := p
	secure.AuthorizeURL = "https://idp.example.com/authorize"
	secure.TokenURL = "https://idp.example.com/token"
	secure.UserinfoURL = "https://idp.example.com/userinfo"
	cfg := adminityRuntimeConfig()
	cfg.Social.Providers = []authconfig.SocialProvider{secure}
	if rec, _ := f.c.do("POST", "/admin/api/auth-constructor/validate", cfg); rec.Code != http.StatusOK {
		t.Fatalf("HTTPS provider: %d %s", rec.Code, rec.Body)
	}

	cfg.Social.Providers = []authconfig.SocialProvider{p}
	saveConstructorConfig(t, f.c, cfg)
	f.start()
	f.login()
	expectSocialButtons(t, f.c, "custom")
	rec, _ := f.c.send("GET", startTenantConnect(t, f.c, f.a, "custom"), nil)
	expectLocation(t, rec, "/admin/profile?socialLinked=1")
}

func TestTenantSocialPolicyIgnoresUnsafeSavedConfiguration(t *testing.T) {
	f := newTenantSocialFixture(t)
	t.Setenv("DATABASE_URL", "test-secret")
	t.Setenv("APP_KEY", "test-secret")

	var mu sync.Mutex
	var lookups []string
	values := map[string]string{
		"DATABASE_URL":                        "test-secret",
		"APP_KEY":                             "test-secret",
		"FASTYGO_TEST_IDP_ID":                 "test-client",
		"FASTYGO_TEST_IDP_SECRET":             "test-secret",
		"FASTYGO_AUTH_SOCIAL_TEST_IDP_ID":     "test-client",
		"FASTYGO_AUTH_SOCIAL_TEST_IDP_SECRET": "test-secret",
	}
	// Static operator providers follow the same rules.
	legacy := f.b.provider("operator")
	legacy.ClientIDEnv = "FASTYGO_TEST_IDP_ID"
	legacy.ClientSecretEnv = "FASTYGO_TEST_IDP_SECRET"
	invalidStatic := adminityRuntimeConfig()
	invalidStatic.Social.Providers = []authconfig.SocialProvider{legacy}
	if _, err := panel.NewSocialAuth(invalidStatic, func(string) string {
		t.Fatal("invalid static provider read a credential")
		return ""
	}, true); err == nil {
		t.Fatal("static provider accepted credential names outside the allowed namespace")
	}
	staticProvider := f.tenantProvider(f.b, "operator")
	static := adminityRuntimeConfig()
	static.Social.Providers = []authconfig.SocialProvider{staticProvider}
	var err error
	f.cfg.Social, err = panel.NewSocialAuth(static, func(k string) string {
		mu.Lock()
		defer mu.Unlock()
		lookups = append(lookups, k)
		return values[k]
	}, true)
	if err != nil {
		t.Fatal(err)
	}

	badDB := f.tenantProvider(f.a, "baddb")
	badDB.ClientSecretEnv = "DATABASE_URL"
	badKey := builtinTenantProvider("google")
	badKey.ClientIDEnv = "APP_KEY"
	stolen := f.tenantProvider(f.a, "stolen")
	stolen.ClientIDEnv = legacy.ClientIDEnv
	stolen.ClientSecretEnv = legacy.ClientSecretEnv
	insecure := f.tenantProvider(f.a, "insecure")
	insecure.TokenURL = "http://idp.example.com/token"
	good := f.tenantProvider(f.a, "good")
	// An invalid provider must not block another tenant's valid provider of the same name.
	laterGood := badDB
	laterGood.ClientSecretEnv = good.ClientSecretEnv

	f.saved(meta.DefaultTenant, false, badDB, badKey, stolen, insecure, good, staticProvider)
	f.saved("beta", false, laterGood)

	f.start()
	f.login()
	expectSocialButtons(t, f.c, "good", "operator")
	for _, name := range []string{"baddb", "google", "stolen", "insecure"} {
		rec, _ := f.c.do("POST", "/admin/api/profile/social/"+name+"/connect", nil)
		if rec.Code == http.StatusOK {
			t.Fatalf("unsafe provider %s started a connection: %s", name, rec.Body)
		}
		rec, _ = f.c.send("GET", "/admin/api/auth/social/"+name+"/redirect", nil)
		expectLocation(t, rec, "/admin/login?socialError=social_not_configured")
	}

	// Saving an unchanged operator provider remains possible.
	cfg := adminityRuntimeConfig()
	cfg.Social.Providers = []authconfig.SocialProvider{staticProvider}
	tenantSwitch(t, f.c, "gamma")
	saveConstructorConfig(t, f.c, cfg)
	expectSocialButtons(t, f.c, "operator")

	get, _ := f.c.send("GET", "/admin/api/auth-constructor", nil)
	if get.Code != http.StatusOK {
		t.Fatalf("constructor GET: %d %s", get.Code, get.Body)
	}
	for _, name := range []string{"DATABASE_URL", "APP_KEY", "FASTYGO_TEST_IDP_SECRET"} {
		if strings.Contains(get.Body.String(), name) {
			t.Fatalf("constructor returned removed credential %s: %s", name, get.Body)
		}
	}

	tenantSwitch(t, f.c, "beta")
	expectSocialButtons(t, f.c, "baddb")

	rec, _ := f.c.send("GET", startTenantConnect(t, f.c, f.a, "baddb"), nil)
	expectLocation(t, rec, "/admin/profile?socialLinked=1")

	mu.Lock()
	defer mu.Unlock()
	for _, name := range lookups {
		if name == "DATABASE_URL" || name == "APP_KEY" {
			t.Fatalf("unsafe environment variable %s was read; lookups: %v", name, lookups)
		}
	}
	if !slices.Contains(lookups, good.ClientSecretEnv) {
		t.Fatal(fmt.Sprint("allowed credentials were not read: ", lookups))
	}
}

func TestTenantSocialPolicyHTTPSOutsideDevelopment(t *testing.T) {
	for _, raw := range []string{"https://idp.example.com/token", "http://localhost:8080/token", "http://127.0.0.1:8080/token", "http://[::1]:8080/token", "http://example.com/token", "http://127.0.0.2/token"} {
		for _, dev := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dev=%v", raw, dev), func(t *testing.T) {
				p := authconfig.SocialProvider{
					Name: "custom", Kind: "oidc", Scopes: []string{},
					ClientIDEnv: "FASTYGO_AUTH_SOCIAL_ID", ClientSecretEnv: "FASTYGO_AUTH_SOCIAL_SECRET",
					AuthorizeURL: raw, TokenURL: raw, UserinfoURL: raw,
				}
				cfg := adminityRuntimeConfig()
				cfg.Social.Providers = []authconfig.SocialProvider{p}
				m := openMeta(t, ":memory:")
				data, err := authconfig.Marshal(cfg)
				if err != nil {
					// Legacy saved configurations predate the current validation rules.
					data, err = json.Marshal(cfg)
					if err != nil {
						t.Fatal(err)
					}
				}
				if err := m.PutAppSettings(context.Background(), meta.DefaultTenant, map[string]string{"auth.constructor.config": string(data)}); err != nil {
					t.Fatal(err)
				}
				want := raw == "https://idp.example.com/token" || dev && (raw == "http://localhost:8080/token" || raw == "http://127.0.0.1:8080/token" || raw == "http://[::1]:8080/token")
				union, err := panel.TenantSocialAuth(context.Background(), nil, m, dev)
				if err != nil {
					t.Fatal(err)
				}
				if union.Enabled() != want {
					t.Fatalf("startup enabled=%v, want %v", union.Enabled(), want)
				}
				pn := panel.New(nil, m, panel.Config{Dev: dev})
				if got := panel.TenantSocialProviderAllowedForTest(pn, p); got != want {
					t.Fatalf("allowed=%v, want %v", got, want)
				}
			})
		}
	}
}

func TestStaticSocialLoopbackRequiresDevelopment(t *testing.T) {
	f := newTenantSocialFixture(t)
	cfg := adminityRuntimeConfig()
	cfg.Social.Providers = []authconfig.SocialProvider{f.tenantProvider(f.a, "custom")}
	env := func(k string) string {
		return map[string]string{"FASTYGO_AUTH_SOCIAL_TEST_IDP_ID": "test-client", "FASTYGO_AUTH_SOCIAL_TEST_IDP_SECRET": "test-secret"}[k]
	}
	if _, err := panel.NewSocialAuth(cfg, env); err == nil {
		t.Fatal("static loopback HTTP provider accepted by default")
	}
	dev, err := panel.NewSocialAuth(cfg, env, true)
	if err != nil {
		t.Fatal(err)
	}
	union, err := panel.TenantSocialAuth(context.Background(), dev, f.m, true)
	if err != nil || !union.Enabled() {
		t.Fatalf("development startup: %v", err)
	}
	if _, err := panel.TenantSocialAuth(context.Background(), dev, f.m); err == nil {
		t.Fatal("development provider accepted by production startup")
	}
	f.cfg.Dev = false
	f.cfg.Social = dev
	f.start()
	if f.p.Social() != nil && f.p.Social().Enabled() {
		t.Fatal("production panel kept a development provider")
	}

}
