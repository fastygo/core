package panel

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	fgauth "github.com/fastygo/auth"
	"github.com/fastygo/server/pkg/service"
	laravel "go.laravel.com"
	lgauth "go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	_ "modernc.org/sqlite"

	"github.com/fastygo/core/meta"
)

func newInternalTestPanel(t testing.TB, svc *service.CoreService, m *meta.Store, cfg Config) (*Panel, http.Handler) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "auth.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	ctx := context.Background()
	if err := fgauth.EnsureSystemTables(ctx, raw, fgauth.SQLite); err != nil {
		t.Fatal(err)
	}
	users := fgauth.NewUsers(raw, fgauth.SQLite)
	if cfg.Dev {
		seedLowCostInternalAdmin(t, raw)
		if _, err := users.SeedDevAdmin(ctx, func(k string) string {
			return map[string]string{"FASTYGO_AUTH_DEV_SEED": "1", "APP_ENV": "local"}[k]
		}); err != nil {
			t.Fatal(err)
		}
		lowerInternalPasswordCost(t, raw)
	}
	tokens := fgauth.NewTokenGuard(raw, fgauth.SQLite, users, fgauth.TokenGuardOptions{
		TenantColumn:  true,
		RevokedColumn: true,
	})
	cfg.Users = users
	cfg.Tokens = tokens
	p := New(svc, m, cfg)
	if err := p.SeedRoles(ctx); err != nil {
		t.Fatal(err)
	}
	opts := laravel.Options{
		Drivers: []db.Driver{sqlite.Driver},
		Users:   []laravel.UserProvider{laravel.Users[fgauth.User](users)},
		Configure: func(c *config.Config, _ *config.Env) {
			c.App.Key = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
			c.App.URL = "http://example.com"
			c.Database.Default = ""
			c.Database.URL = "sqlite://" + path
			c.Session.Driver = "database"
			c.Session.Table = "sessions"
			c.Session.Cookie = "laravel_session"
		},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Remove(middleware.ValidateCSRFToken{}, middleware.TrustHosts{})
			m.Web = append(m.Web, fgauth.RememberHash{}, lgauth.Session[fgauth.User]{}, fgauth.SessionBridge{})
		},
		Routes: laravel.Routes{
			Web: func(r *routing.Router, _ *config.Config) {
				func(g *routing.Router) {
					Mount(g, p)
				}(r)
			},
		},
	}
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	return p, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rec, ok := w.(*httptest.ResponseRecorder); ok {
			app.ServeHTTP(internalDeadlineRecorder{rec}, r)
			return
		}
		app.ServeHTTP(w, r)
	})
}
