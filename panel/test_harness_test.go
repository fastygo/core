package panel_test

import (
	"context"
	"database/sql"
	"net/http"
	"path/filepath"
	"testing"

	"sync"

	fgauth "github.com/fastygo/auth"
	"github.com/fastygo/server/pkg/service"
	laravel "go.laravel.com"
	lgauth "go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/mail"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	_ "modernc.org/sqlite"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

type captureTransport struct {
	mu     sync.Mutex
	emails []*mail.Email
}

func (c *captureTransport) Send(_ context.Context, email *mail.Email) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.emails = append(c.emails, email)
	return nil
}

func (c *captureTransport) Last() *mail.Email {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.emails) == 0 {
		return nil
	}
	return c.emails[len(c.emails)-1]
}

type testAuthEnv struct {
	db     *sql.DB
	dbURL  string
	users  *fgauth.Users
	tokens *fgauth.TokenGuard
	mail   *captureTransport
}

func openTestAuthEnv(t testing.TB, seedDev bool) *testAuthEnv {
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
	if seedDev {
		seedLowCostAdmin(t, raw)
		if _, err := users.SeedDevAdmin(ctx, func(k string) string {
			return map[string]string{"FASTYGO_AUTH_DEV_SEED": "1", "APP_ENV": "local"}[k]
		}); err != nil {
			t.Fatal(err)
		}
	}
	tokens := fgauth.NewTokenGuard(raw, fgauth.SQLite, users, fgauth.TokenGuardOptions{
		TenantColumn:  true,
		RevokedColumn: true,
	})
	if seedDev {
		lowerPasswordCost(t, raw, "admin@localhost", "admin@123")
	}
	return &testAuthEnv{
		db:     raw,
		dbURL:  "sqlite://" + path,
		users:  users,
		tokens: tokens,
		mail:   &captureTransport{},
	}
}

func mountTestPanel(t testing.TB, p *panel.Panel, env *testAuthEnv) http.Handler {
	t.Helper()
	opts := laravel.Options{
		Drivers: []db.Driver{sqlite.Driver},
		Users:   []laravel.UserProvider{laravel.Users[fgauth.User](env.users)},
		Mailers: map[string]mail.Transport{"log": env.mail},
		Configure: func(cfg *config.Config, _ *config.Env) {
			cfg.App.Key = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
			cfg.App.URL = "http://example.com"
			cfg.App.Debug = true
			cfg.Database.Default = ""
			cfg.Database.URL = env.dbURL
			cfg.Session.Driver = "database"
			cfg.Session.Table = "sessions"
			cfg.Session.Cookie = "laravel_session"
		},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Remove(middleware.ValidateCSRFToken{}, middleware.TrustHosts{})
			m.Global = panel.WithStreamingUploads(m.Global)
			m.Web = append(m.Web, fgauth.RememberHash{}, lgauth.Session[fgauth.User]{}, fgauth.SessionBridge{})
		},
		Routes: laravel.Routes{
			Web: func(r *routing.Router, _ *config.Config) {
				func(g *routing.Router) {
					panel.Mount(g, p)
					mountedTestRoutes[p] = g.Routes
				}(r)
			},
		},
	}
	if social := p.Social(); social.Enabled() {
		opts.Register = social.Register
		base := opts.Configure
		opts.Configure = func(cfg *config.Config, e *config.Env) {
			base(cfg, e)
			if err := social.ApplyBuiltin(&cfg.Social); err != nil {
				t.Error(err)
			}
		}
	}
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	return withTestDeadlines(app)
}

func newTestPanel(t testing.TB, svc *service.CoreService, m *meta.Store, cfg panel.Config) (*client, *panel.Panel, *testAuthEnv) {
	t.Helper()
	env := openTestAuthEnv(t, cfg.Dev)
	if cfg.Users == nil {
		cfg.Users = env.users
	}
	if cfg.Tokens == nil {
		cfg.Tokens = env.tokens
	}
	p := panel.New(svc, m, cfg)
	if err := p.SeedRoles(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := mountTestPanel(t, p, env)
	return &client{t: t, h: h}, p, env
}
