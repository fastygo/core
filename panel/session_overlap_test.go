package panel_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	fgauth "github.com/fastygo/auth"
	laravel "go.laravel.com"
	lgauth "go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/mail"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/session"
	"go.laravel.com/web"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

// overlapStore records every session ID written so tests can inspect memory sessions too.
type overlapStore struct {
	session.Store
	mu  sync.Mutex
	ids map[string]bool
}

func (s *overlapStore) Write(ctx context.Context, id string, payload []byte, w session.Write) error {
	s.mu.Lock()
	s.ids[id] = true
	s.mu.Unlock()
	return s.Store.Write(ctx, id, payload, w)
}

type overlapUserStore struct {
	*overlapStore
	users session.UserSessions
}

func (s overlapUserStore) DestroyOthers(ctx context.Context, user, except string) error {
	return s.users.DestroyOthers(ctx, user, except)
}

type overlapGate struct {
	started chan struct{}
	release chan struct{}
	done    chan *httptest.ResponseRecorder
	mutate  func(*session.Session)
	once    sync.Once
}

type overlapFixture struct {
	t         *testing.T
	kind      string
	store     *overlapStore
	raw       *sql.DB
	env       *testAuthEnv
	p         *panel.Panel
	h         http.Handler
	gates     sync.Map
	before    atomic.Pointer[func(*session.Session)]
	cookieIDs sync.Map
	seq       atomic.Int64
}

type overlapMiddleware struct{ f *overlapFixture }

func (m overlapMiddleware) Handle(r *web.Request, next web.Next) *web.Response {
	var res *web.Response
	res = next(r)
	if r.Header.Get("X-Test-Change") == "1" {
		if fn := m.f.before.Load(); fn != nil {
			(*fn)(r.Session())
			res = web.NoContent()
		}
	}
	defer func() {
		if holder, ok := r.Context().Value(overlapHolderKey{}).(*overlapHolder); ok {
			holder.id = r.Session().ID()
		}
	}()
	if key := r.Header.Get("X-Test-Hold"); key != "" {
		v, _ := m.f.gates.Load(key)
		g := v.(*overlapGate)
		if g.mutate != nil {
			g.mutate(r.Session())
		}
		close(g.started)
		select {
		case <-g.release:
		case <-time.After(20 * time.Second):
		}
	}
	return res
}

func overlapPostgresDSN(t *testing.T) string {
	t.Helper()
	base := os.Getenv("CORE_TEST_POSTGRES_DSN")
	if base == "" {
		t.Skip("CORE_TEST_POSTGRES_DSN is not set")
	}
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("overlap_%d_%d", time.Now().UnixNano(), schemaSeq.Add(1))
	if _, err := db.Exec("CREATE SCHEMA " + schema); err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec("DROP SCHEMA " + schema + " CASCADE")
		db.Close()
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func forEachOverlapStore(t *testing.T, fn func(t *testing.T, f *overlapFixture)) {
	t.Helper()
	for _, kind := range []string{"memory", "sqlite", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			fn(t, newOverlapFixture(t, kind))
		})
	}
}

func newOverlapFixture(t *testing.T, kind string, tenancy ...*panel.Tenancy) *overlapFixture {
	t.Helper()
	f := &overlapFixture{t: t, kind: kind, env: openTestAuthEnv(t, true)}
	var base session.Store
	if kind == "memory" {
		base = session.NewMemoryStore(2 * time.Hour)
	} else {
		driver, dsn := "sqlite", filepath.Join(t.TempDir(), "sessions.db")
		lgDSN := "sqlite://" + dsn
		lgDriver := sqlite.Driver
		if kind == "postgres" {
			driver = "pgx"
			dsn = overlapPostgresDSN(t)
			lgDSN = dsn
			lgDriver = postgres.Driver
		}
		raw, err := sql.Open(driver, dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = raw.Close() })
		if _, err := raw.Exec("CREATE TABLE sessions (id TEXT PRIMARY KEY, user_id TEXT NULL, ip_address TEXT NULL, user_agent TEXT NULL, payload TEXT NOT NULL, last_activity TIMESTAMP NOT NULL)"); err != nil {
			t.Fatal(err)
		}
		conn, err := db.Open(db.Config{URL: lgDSN}, lgDriver)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		f.raw = raw
		base = session.NewDatabaseStore(conn, "sessions", 2*time.Hour)
	}
	f.store = &overlapStore{Store: base, ids: map[string]bool{}}
	var registered session.Store = f.store
	if users, ok := base.(session.UserSessions); ok {
		registered = overlapUserStore{overlapStore: f.store, users: users}
	}
	m, err := meta.Open(context.Background(), filepath.Join(t.TempDir(), "meta.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	cfg := panel.Config{Dev: true, Users: f.env.users, Tokens: f.env.tokens}
	if len(tenancy) > 0 {
		cfg.Tenancy = tenancy[0]
	}
	f.p = panel.New(nil, m, cfg)
	if err := f.p.SeedRoles(context.Background()); err != nil {
		t.Fatal(err)
	}
	app, err := laravel.New(laravel.Options{
		Drivers:       []db.Driver{sqlite.Driver},
		Users:         []laravel.UserProvider{laravel.Users[fgauth.User](f.env.users)},
		Mailers:       map[string]mail.Transport{"log": f.env.mail},
		SessionStores: map[string]session.Store{"overlap": registered},
		Configure: func(cfg *config.Config, _ *config.Env) {
			cfg.App.Key = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
			cfg.App.URL = "http://example.com"
			cfg.App.Debug = true
			cfg.Database.Default = ""
			cfg.Database.URL = f.env.dbURL
			cfg.Session.Driver = "overlap"
			cfg.Session.Cookie = "laravel_session"
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Remove(middleware.ValidateCSRFToken{}, middleware.TrustHosts{})
			m.Web = panel.WithConcurrentSessions(m.Web, cfg.Session.Encrypt)
			m.Web = append(m.Web, fgauth.RememberHash{}, lgauth.Session[fgauth.User]{}, fgauth.SessionBridge{}, overlapMiddleware{f: f})
		},
		Routes: laravel.Routes{Web: func(r *routing.Router, _ *config.Config) { panel.Mount(r, f.p) }},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	f.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		holder := &overlapHolder{}
		rec := httptest.NewRecorder()
		withTestDeadlines(app).ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), overlapHolderKey{}, holder)))
		for _, ck := range rec.Result().Cookies() {
			if ck.Name == "laravel_session" && holder.id != "" {
				f.cookieIDs.Store(ck.Value, holder.id)
			}
		}
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	})
	return f
}

type overlapHolderKey struct{}
type overlapHolder struct{ id string }

func cloneOverlapClient(c *client) *client {
	out := *c
	out.cookies = map[string]*http.Cookie{}
	for k, v := range c.cookies {
		cp := *v
		out.cookies[k] = &cp
	}
	if c.cookie != nil {
		cp := *c.cookie
		out.cookie = &cp
	}
	return &out
}

func (f *overlapFixture) overlapID(c *client) string {
	if ck := c.cookies["laravel_session"]; ck != nil {
		if id, ok := f.cookieIDs.Load(ck.Value); ok {
			return id.(string)
		}
		f.t.Fatal("could not resolve session cookie to a stored session ID")
	}
	return ""
}

func (f *overlapFixture) login(user, pass string) *client {
	f.t.Helper()
	c := &client{t: f.t, h: f.h}
	if code := c.login(user, pass); code != http.StatusOK {
		f.t.Fatalf("login %s: %d", user, code)
	}
	c.noConfirm = true
	return c
}

func (f *overlapFixture) req(c *client, method, path string, body any) map[string]any {
	f.t.Helper()
	rec, out := c.send(method, path, body)
	if rec.Code < 200 || rec.Code >= 300 {
		f.t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	if csrf, ok := out["csrf"].(string); ok && csrf != "" {
		c.csrf = csrf
	} else if _, has := c.cookies["laravel_session"]; has && method != http.MethodGet {
		// Regeneration returns a new CSRF token; refresh it from the session response
		// where the endpoint itself does not include it.
		if path != "/admin/api/auth/logout" {
			me, out := c.send(http.MethodGet, "/admin/api/auth/me", nil)
			if me.Code == http.StatusOK {
				c.csrf, _ = out["csrf"].(string)
			}
		}
	}
	return out
}

func (f *overlapFixture) confirm(c *client) {
	f.t.Helper()
	f.req(c, "POST", "/admin/api/auth/confirm", map[string]string{"password": c.pass})
}

func (f *overlapFixture) change(c *client, fn func(*session.Session)) {
	f.t.Helper()
	f.before.Store(&fn)
	defer f.before.Store(nil)
	req := httptest.NewRequest("GET", "/admin/api/auth/me", nil)
	req.Header.Set("X-Test-Change", "1")
	for _, ck := range c.cookies {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	for _, ck := range rec.Result().Cookies() {
		c.cookies[ck.Name] = ck
		if ck.Name == "laravel_session" {
			c.cookie = ck
		}
	}
	if rec.Code != http.StatusNoContent {
		f.t.Fatalf("test session change: %d %s", rec.Code, rec.Body)
	}
}

func (f *overlapFixture) data(id string) map[string]any {
	f.t.Helper()
	b, err := f.store.Read(context.Background(), id)
	if err != nil {
		f.t.Fatal(err)
	}
	if b == nil {
		return nil
	}
	var p struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		f.t.Fatal(err)
	}
	return p.Data
}

func overlapValue(data map[string]any, path ...string) any {
	var cur any = data
	for _, k := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[k]
	}
	return cur
}

func (f *overlapFixture) all() map[string]map[string]any {
	f.t.Helper()
	f.store.mu.Lock()
	ids := make([]string, 0, len(f.store.ids))
	for id := range f.store.ids {
		ids = append(ids, id)
	}
	f.store.mu.Unlock()
	out := map[string]map[string]any{}
	for _, id := range ids {
		if d := f.data(id); d != nil {
			out[id] = d
		}
	}
	return out
}

func (f *overlapFixture) hold(c *client, mutate func(*session.Session)) func() {
	f.t.Helper()
	g := &overlapGate{started: make(chan struct{}), release: make(chan struct{}), done: make(chan *httptest.ResponseRecorder, 1), mutate: mutate}
	key := fmt.Sprint(f.seq.Add(1))
	f.gates.Store(key, g)
	cp := cloneOverlapClient(c)
	req := httptest.NewRequest("GET", "/admin/api/dashboard", nil)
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
	release := func() { g.once.Do(func() { close(g.release) }) }
	f.t.Cleanup(release)
	select {
	case <-g.started:
	case rec := <-g.done:
		f.t.Fatalf("background request ended before being held: %d %s", rec.Code, rec.Body)
	case <-time.After(10 * time.Second):
		f.t.Fatal("background request did not start")
	}
	return func() {
		f.t.Helper()
		release()
		select {
		case rec := <-g.done:
			if rec.Code >= 500 {
				f.t.Fatalf("late background request: %d %s", rec.Code, rec.Body)
			}
		case <-time.After(10 * time.Second):
			f.t.Fatal("background request did not finish")
		}
	}
}

// overlap runs the foreground action while a dashboard request is held
// between loading its session and saving it.
func (f *overlapFixture) overlap(c *client, action func()) {
	f.t.Helper()
	finish := f.hold(c, nil)
	action()
	finish()
}

func (f *overlapFixture) assertEnded(old *client) {
	f.t.Helper()
	id := f.overlapID(old)
	if d := f.data(id); d != nil {
		f.t.Fatalf("ended session was restored: %v", d)
	}
	replay := cloneOverlapClient(old)
	rec, _ := replay.send("GET", "/admin/api/auth/me", nil)
	if rec.Code != http.StatusUnauthorized {
		f.t.Fatalf("ended session replay: %d %s", rec.Code, rec.Body)
	}
}

func (f *overlapFixture) assertGuest() {
	f.t.Helper()
	for id, d := range f.all() {
		if overlapValue(d, "_auth", "web", "id") != nil || overlapValue(d, "auth", "password_confirmed_at") != nil {
			f.t.Fatalf("session %s retained identity or password confirmation: %v", id, d)
		}
	}
}

func (f *overlapFixture) assertSignedIn(c *client) map[string]any {
	f.t.Helper()
	return f.req(c, "GET", "/admin/api/auth/me", nil)
}

func (f *overlapFixture) assertConfirmed(c *client, want bool) {
	f.t.Helper()
	out := f.req(c, "GET", "/admin/api/auth/confirm", nil)
	if out["confirmed"] != want {
		f.t.Fatalf("password confirmed = %v, want %v", out["confirmed"], want)
	}
}

func TestOverlapLogout(t *testing.T) {
	forEachOverlapStore(t, func(t *testing.T, f *overlapFixture) {
		c := f.login("admin", "admin@123")
		f.confirm(c)
		old := cloneOverlapClient(c)
		if d := f.data(f.overlapID(old)); overlapValue(d, "_auth", "web", "id") == nil || overlapValue(d, "auth", "password_confirmed_at") == nil {
			t.Fatalf("initial session is missing identity or confirmation: %v", d)
		}
		f.overlap(c, func() { f.req(c, "POST", "/admin/api/auth/logout", nil) })
		f.assertEnded(old)
		f.assertGuest()
	})
}

func TestOverlapLoginRegenerate(t *testing.T) {
	forEachOverlapStore(t, func(t *testing.T, f *overlapFixture) {
		t.Run("guest session", func(t *testing.T) {
			// Logging out leaves a stored guest session.
			g := f.login("admin", "admin@123")
			f.req(g, "POST", "/admin/api/auth/logout", nil)
			oldID := f.overlapID(g)
			if oldID == "" || f.data(oldID) == nil {
				t.Fatal("guest session was not created")
			}
			f.overlap(g, func() {
				if code := g.login("admin", "admin@123"); code != http.StatusOK {
					t.Fatalf("login: %d", code)
				}
			})
			if f.overlapID(g) == oldID {
				t.Fatal("login did not regenerate the session")
			}
			if d := f.data(oldID); d != nil {
				t.Fatalf("pre-login session was restored: %v", d)
			}
			f.assertSignedIn(g)
		})
		t.Run("signed-in session", func(t *testing.T) {
			c := f.login("admin", "admin@123")
			f.confirm(c)
			old := cloneOverlapClient(c)
			f.overlap(c, func() {
				if code := c.login("admin", "admin@123"); code != http.StatusOK {
					t.Fatalf("login: %d", code)
				}
			})
			if f.overlapID(c) == f.overlapID(old) {
				t.Fatal("login did not regenerate the session")
			}
			f.assertEnded(old)
			f.assertSignedIn(c)
			if v := overlapValue(f.data(f.overlapID(c)), "auth", "password_confirmed_at"); v != nil {
				t.Fatalf("new login inherited previous password confirmation: %v", v)
			}
		})
	})
}

func TestOverlapPasswordChange(t *testing.T) {
	forEachOverlapStore(t, func(t *testing.T, f *overlapFixture) {
		c := f.login("admin", "admin@123")
		f.confirm(c)
		other := f.login("admin", "admin@123")
		f.confirm(other)
		old, oldOther := cloneOverlapClient(c), cloneOverlapClient(other)
		finish := f.hold(c, nil)
		finishOther := f.hold(other, nil)
		f.req(c, "POST", "/admin/api/profile/password", map[string]string{
			"currentPassword": "admin@123",
			"newPassword":     "profile-pass-456",
		})
		current := f.data(f.overlapID(c))
		finish()
		finishOther()

		if f.overlapID(c) == f.overlapID(old) {
			t.Fatal("password change did not regenerate the session")
		}
		f.assertEnded(old)
		got := f.data(f.overlapID(c))
		if !reflect.DeepEqual(overlapValue(got, "_auth"), overlapValue(current, "_auth")) {
			t.Fatalf("password fingerprint changed after late write: before %v, after %v", current["_auth"], got["_auth"])
		}
		if overlapValue(current, "_auth", "web", "fingerprint") == nil {
			t.Fatal("session has no password fingerprint")
		}
		f.assertSignedIn(c)

		// Stores without per-user indexing retain another device's row until its
		// next request, which must reject the old password fingerprint.
		if f.kind != "memory" && f.data(f.overlapID(oldOther)) != nil {
			t.Fatal("late write restored another device's revoked session")
		}
		otherID := f.overlapID(oldOther)
		rec, _ := oldOther.send("GET", "/admin/api/auth/me", nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("other device after password change: %d %s", rec.Code, rec.Body)
		}
		if d := f.data(otherID); d != nil {
			t.Fatalf("revoked device session remains: %v", d)
		}
		replayed := f.data(f.overlapID(oldOther))
		if overlapValue(replayed, "_auth") != nil || overlapValue(replayed, "auth", "password_confirmed_at") != nil {
			t.Fatalf("replayed device retained identity or confirmation: %v", replayed)
		}
		bad := &client{t: t, h: f.h}
		if code := bad.login("admin", "admin@123"); code != http.StatusUnauthorized {
			t.Fatalf("old password login: %d", code)
		}
	})
}

func TestOverlapRoleDowngrade(t *testing.T) {
	forEachOverlapStore(t, func(t *testing.T, f *overlapFixture) {
		ctx := context.Background()
		if _, err := f.env.users.CreateUser(ctx, "second@example.com", "second", "admin", "second-pass-123"); err != nil {
			t.Fatal(err)
		}
		lowerPasswordCost(t, f.env.db, "second@example.com", "second-pass-123")
		admin := f.login("admin", "admin@123")
		c := f.login("second", "second-pass-123")
		f.confirm(c)
		f.req(c, "GET", "/admin/api/roles", nil)
		f.overlap(c, func() {
			f.confirm(admin)
			f.req(admin, "PUT", "/admin/api/users/second", map[string]any{"name": "second", "role": "viewer"})
		})
		me := f.assertSignedIn(c)
		if role := overlapValue(me, "user", "role"); role != "viewer" {
			t.Fatalf("role = %v, want viewer", role)
		}
		if v := overlapValue(me, "can", "admin"); v != nil {
			t.Fatalf("downgraded user retained admin permissions: %v", v)
		}
		rec, _ := c.send("GET", "/admin/api/roles", nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("downgraded user read roles: %d %s", rec.Code, rec.Body)
		}
		role, err := panel.ForTestMeta(f.p).UserRole(ctx, "second")
		if err != nil || role != "viewer" {
			t.Fatalf("stored role = %q, %v", role, err)
		}
	})
}

func TestOverlapTwoFactor(t *testing.T) {
	forEachOverlapStore(t, func(t *testing.T, f *overlapFixture) {
		c := f.login("admin", "admin@123")

		// Starting enrollment adds setup state that an earlier background request
		// must not erase.
		var secret string
		f.overlap(c, func() {
			out := f.req(c, "POST", "/admin/api/profile/two-factor/enable", nil)
			secret, _ = out["secret"].(string)
		})
		if secret == "" || overlapValue(f.data(f.overlapID(c)), "auth", "two_factor_setup") == nil {
			t.Fatal("background request erased newly started two-factor setup")
		}

		// Cancelling enrollment deletes the pending setup.
		f.confirm(c)
		f.overlap(c, func() {
			f.req(c, "POST", "/admin/api/profile/two-factor/disable", nil)
		})
		if v := overlapValue(f.data(f.overlapID(c)), "auth", "two_factor_setup"); v != nil {
			t.Fatal("background request restored cancelled two-factor setup")
		}

		out := f.req(c, "POST", "/admin/api/profile/two-factor/enable", nil)
		secret, _ = out["secret"].(string)
		old := cloneOverlapClient(c)
		f.overlap(c, func() {
			f.req(c, "POST", "/admin/api/profile/two-factor/confirm", map[string]string{
				"code": testTOTP(t, secret, time.Now().Add(-30*time.Second)),
			})
		})
		f.assertEnded(old)
		if v := overlapValue(f.data(f.overlapID(c)), "auth", "two_factor_setup"); v != nil {
			t.Fatal("enabled two-factor session restored pending setup")
		}

		f.assertSignedIn(c)
		var enabled bool
		if err := f.env.db.QueryRow("SELECT two_factor IS NOT NULL AND two_factor <> '' FROM users WHERE email = ?", "admin@localhost").Scan(&enabled); err != nil || !enabled {
			t.Fatalf("two-factor was not enabled: %v", err)
		}

		other := &client{t: t, h: f.h}
		login, _ := other.send("POST", "/admin/api/auth/login", map[string]string{"username": "admin", "password": "admin@123"})
		if login.Code != http.StatusAccepted {
			t.Fatalf("login with two-factor: %d %s", login.Code, login.Body)
		}

		f.confirm(c)
		old = cloneOverlapClient(c)
		f.overlap(c, func() {
			f.req(c, "POST", "/admin/api/profile/two-factor/disable", nil)
		})
		f.assertEnded(old)
		if err := f.env.db.QueryRow("SELECT two_factor IS NOT NULL AND two_factor <> '' FROM users WHERE email = ?", "admin@localhost").Scan(&enabled); err != nil || enabled {
			t.Fatalf("two-factor was restored after disabling: %v", err)
		}
		for _, d := range f.all() {
			if overlapValue(d, "auth", "two_factor_setup") != nil {
				t.Fatal("two-factor setup returned after disabling")
			}
		}
		f.login("admin", "admin@123")
	})
}

func TestOverlapPasswordConfirmationExpiry(t *testing.T) {
	forEachOverlapStore(t, func(t *testing.T, f *overlapFixture) {
		c := f.login("admin", "admin@123")
		f.confirm(c)

		// A background request that did not confirm the password must preserve a
		// newer confirmation.
		f.change(c, func(s *session.Session) { s.Forget("auth.password_confirmed_at") })
		f.overlap(c, func() { f.confirm(c) })
		f.assertConfirmed(c, true)

		// Explicit removal remains removed.
		f.overlap(c, func() {
			f.req(c, "POST", "/admin/api/profile/two-factor/enable", nil)
			f.change(c, func(s *session.Session) { s.Forget("auth") })
		})
		if v := overlapValue(f.data(f.overlapID(c)), "auth"); v != nil {
			t.Fatalf("deleted authentication data returned: %v", v)
		}
		f.assertConfirmed(c, false)

		// Natural expiry is not extended by a late background write.
		f.confirm(c)
		expired := time.Now().UTC().Add(-time.Hour)
		f.change(c, func(s *session.Session) { s.Put("auth.password_confirmed_at", expired) })
		before := overlapValue(f.data(f.overlapID(c)), "auth", "password_confirmed_at")
		f.overlap(c, func() { f.assertConfirmed(c, false) })
		if after := overlapValue(f.data(f.overlapID(c)), "auth", "password_confirmed_at"); !reflect.DeepEqual(before, after) {
			t.Fatalf("late request changed expired confirmation: %v -> %v", before, after)
		}
		f.assertConfirmed(c, false)

		// A failed confirmation clears the earlier confirmation while a background
		// request carrying that old confirmation is in flight.
		f.confirm(c)
		old := cloneOverlapClient(c)
		f.overlap(c, func() {
			rec, _ := c.send("POST", "/admin/api/auth/confirm", map[string]string{"password": "wrong-password"})
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("failed confirmation: %d %s", rec.Code, rec.Body)
			}
		})
		if v := overlapValue(f.data(f.overlapID(old)), "auth", "password_confirmed_at"); v != nil {
			t.Fatalf("late request restored cleared confirmation: %v", v)
		}
		f.assertConfirmed(c, false)

		// The reverse direction: an old request that initially had no confirmation
		// must retain the explicit confirmation made while it ran.
		f.overlap(c, func() { f.confirm(c) })
		f.assertConfirmed(c, true)

		adminTarget := map[string]any{"name": "Admin", "role": "admin"}
		panel.SetTestConfirmTTL(f.p, time.Nanosecond)
		f.overlap(c, func() { f.assertConfirmed(c, false) })
		f.assertConfirmed(c, false)
		rec, out := c.send("PUT", "/admin/api/users/admin", adminTarget)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("sensitive action after confirmation expiry: %d %s %v", rec.Code, rec.Body, out)
		}
	})
}

func TestOverlapLateRegenerationDoesNotSurviveLogout(t *testing.T) {
	forEachOverlapStore(t, func(t *testing.T, f *overlapFixture) {
		c := f.login("admin", "admin@123")
		f.confirm(c)
		old := cloneOverlapClient(c)
		finish := f.hold(c, func(s *session.Session) { s.Regenerate() })
		f.req(c, "POST", "/admin/api/auth/logout", nil)
		finish()
		f.assertEnded(old)
		f.assertGuest()
	})
}

func TestOverlapExpiredSessionIsNotRevived(t *testing.T) {
	for _, kind := range []string{"sqlite", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			f := newOverlapFixture(t, kind)
			c := f.login("admin", "admin@123")
			f.confirm(c)
			old := cloneOverlapClient(c)
			f.overlap(c, func() {
				if _, err := f.raw.Exec("UPDATE sessions SET last_activity = $1", time.Now().UTC().Add(-24*time.Hour)); err != nil {
					// SQLite does not require $1, so retry with its own placeholder.
					if _, err2 := f.raw.Exec("UPDATE sessions SET last_activity = ?", time.Now().UTC().Add(-24*time.Hour)); err2 != nil {
						t.Fatalf("expire sessions: %v; %v", err, err2)
					}
				}
			})
			f.assertEnded(old)
			f.assertGuest()
		})
	}
}

func TestOverlapTenantSwitchSurvivesStaleRequest(t *testing.T) {
	tenancy := &panel.Tenancy{
		Of: func(context.Context, meta.Session) []panel.Tenant {
			return []panel.Tenant{{ID: "acme", Name: "Acme"}, {ID: "globex", Name: "Globex"}}
		},
	}
	for _, kind := range []string{"memory", "sqlite", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			f := newOverlapFixture(t, kind, tenancy)
			c := f.login("admin", "admin@123")
			current := func() string {
				out := f.req(c, "GET", "/admin/api/meta", nil)
				tp, _ := out["tenancy"].(map[string]any)
				cur, _ := tp["current"].(map[string]any)
				id, _ := cur["id"].(string)
				return id
			}
			if got := current(); got != "acme" {
				t.Fatalf("initial tenant = %q, want acme", got)
			}
			// Hold a dashboard request after it loaded the session, switch tenant,
			// then let the stale request save its old snapshot.
			f.overlap(c, func() {
				f.req(c, "POST", "/admin/api/tenant", map[string]string{"id": "globex"})
			})
			if got := current(); got != "globex" {
				t.Fatalf("tenant after stale concurrent save = %q, want globex", got)
			}
		})
	}
}
