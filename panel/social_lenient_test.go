package panel_test

import (
	"context"
	"net/http"
	"testing"

	authconfig "github.com/fastygo/auth/config"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

func TestStoredAuthConfigDropsAnyInvalidSocialProvider(t *testing.T) {
	f := newTenantSocialFixture(t)
	invalidName := f.tenantProvider(f.a, "Invalid Name")
	invalidKind := f.tenantProvider(f.a, "badkind")
	invalidKind.Kind = "unknown"
	invalidRedirect := f.tenantProvider(f.a, "badredirect")
	invalidRedirect.RedirectURL = "http://example.com/bad callback"
	first := f.tenantProvider(f.a, "first")
	duplicate := f.tenantProvider(f.b, "first")
	invalidFirst := f.tenantProvider(f.a, "second")
	invalidFirst.ClientSecretEnv = "DATABASE_URL"
	second := f.tenantProvider(f.a, "second")

	f.saved(meta.DefaultTenant, false, invalidName, invalidKind, first, invalidRedirect, duplicate, invalidFirst, second)
	union, err := panel.TenantSocialAuth(context.Background(), nil, f.m, true)
	if err != nil || !union.Enabled() {
		t.Fatalf("startup: %v", err)
	}
	f.start()
	f.login()
	expectSocialButtons(t, f.c, "first", "second")

	rec, out := f.c.send("GET", "/admin/api/auth-constructor", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("constructor GET: %d %s", rec.Code, rec.Body)
	}
	cfg, _ := out["config"].(map[string]any)
	social, _ := cfg["social"].(map[string]any)
	providers, _ := social["providers"].([]any)
	if len(providers) != 2 {
		t.Fatalf("constructor providers: %s", rec.Body)
	}
	for i, want := range []string{"first", "second"} {
		p, _ := providers[i].(map[string]any)
		if p["name"] != want || p["authorizeUrl"] != f.a.srv.URL+"/authorize" {
			t.Fatalf("constructor provider %d: %v", i, p)
		}
	}

	// Submitted configurations remain strict.
	submitted := adminityRuntimeConfig()
	submitted.Social.Providers = []authconfig.SocialProvider{first, duplicate}
	if rec, _ := f.c.do("PUT", "/admin/api/auth-constructor", submitted); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate providers submitted: %d %s", rec.Code, rec.Body)
	}

	// Errors outside individual social providers still invalidate the saved configuration.
	_, err = panel.LoadStoredAuthConfigForTest([]byte("{\"version\":1,\"remember\":{\"lifetimeDays\":0},\"social\":{\"providers\":[{\"name\":\"Bad\"}]}}"))
	if err == nil {
		t.Fatal("invalid non-provider setting accepted")
	}
}
