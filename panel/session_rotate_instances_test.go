package panel

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/session"
)

type rotateTarget struct {
	name string
	open func(t *testing.T) (*mergingSessionStore, session.Store)
}

// rotateTargets returns store factories. Each call of a factory for a SQL
// target opens an independent store instance on the same database, which
// models a separate application instance.
type rotateEnv struct {
	name    string
	factory func() (*mergingSessionStore, session.Store)
	ids     func() []string
}

func rotateEnvs(t *testing.T) []rotateEnv {
	t.Helper()
	var envs []rotateEnv
	// The memory store lives in one process, so every request shares one wrapper.
	memory := session.NewMemoryStore(time.Hour)
	memoryWrapper := &mergingSessionStore{Store: memory}
	envs = append(envs, rotateEnv{name: "memory", factory: func() (*mergingSessionStore, session.Store) {
		return memoryWrapper, memory
	}})

	addSQL := func(name, url string, driver db.Driver, raw *sql.DB) {
		envs = append(envs, rotateEnv{name: name, factory: func() (*mergingSessionStore, session.Store) {
			conn, err := db.Open(db.Config{URL: url}, driver)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = conn.Close() })
			base := session.NewDatabaseStore(conn, "sessions", time.Hour)
			sqlStore := sqlSessionsOf(base)
			if sqlStore == nil {
				t.Fatal("database session store was not detected")
			}
			return &mergingSessionStore{Store: base, sql: sqlStore}, base
		}, ids: func() []string {
			rows, err := raw.Query("SELECT id, payload FROM sessions")
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var out []string
			for rows.Next() {
				var id, payload string
				if err := rows.Scan(&id, &payload); err != nil {
					t.Fatal(err)
				}
				out = append(out, id+" "+payload)
			}
			return out
		}})
	}

	path := filepath.Join(t.TempDir(), "sessions.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	if _, err := raw.Exec("CREATE TABLE sessions (id TEXT PRIMARY KEY, user_id TEXT NULL, ip_address TEXT NULL, user_agent TEXT NULL, payload TEXT NOT NULL, last_activity TIMESTAMP NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	addSQL("sqlite", "sqlite://"+path, sqlite.Driver, raw)

	if dsn := os.Getenv("CORE_TEST_POSTGRES_DSN"); dsn != "" {
		pg, err := sql.Open("pgx", dsn)
		if err != nil {
			t.Fatal(err)
		}
		schema := fmt.Sprintf("rotate_%d", time.Now().UnixNano())
		if _, err := pg.Exec("CREATE SCHEMA " + schema); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = pg.Exec("DROP SCHEMA " + schema + " CASCADE")
			_ = pg.Close()
		})
		if _, err := pg.Exec("SET search_path TO " + schema); err != nil {
			t.Fatal(err)
		}
		if _, err := pg.Exec("CREATE TABLE sessions (id TEXT PRIMARY KEY, user_id TEXT NULL, ip_address TEXT NULL, user_agent TEXT NULL, payload TEXT NOT NULL, last_activity TIMESTAMP NOT NULL)"); err != nil {
			t.Fatal(err)
		}
		addSQL("postgres", dsn+"&search_path="+schema, postgres.Driver, pg)
	}
	return envs
}

var rotateUserPayload = []byte(`{"token":"tok","data":{"_auth":{"web":{"id":"user-1"}},"auth":{"password_confirmed_at":"2027-01-01T00:00:00Z"}}}`)

func assertNoIdentity(t *testing.T, env rotateEnv, stores []session.Store, ids ...string) {
	t.Helper()
	for _, id := range ids {
		got, err := stores[0].Read(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if got != nil && payloadUser(got) != "" {
			t.Fatalf("session %s still signed in after logout: %s", id, got)
		}
	}
	if env.ids != nil {
		for _, row := range env.ids() {
			if payloadUser([]byte(row[41:])) != "" {
				t.Fatalf("a signed-in session survived logout: %s", row)
			}
		}
	}
}

// logoutRequest models logout: it loads the cookie session, invalidates it
// (Destroy of the old ID) and writes a fresh guest session.
func logoutRequest(t *testing.T, store *mergingSessionStore, id string, loaded bool) (context.Context, bool) {
	t.Helper()
	ctx, _ := rotateSnapshot(id, nil)
	var found bool
	if !loaded {
		b, err := store.Read(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		found = b != nil
	} else {
		found = true
	}
	return ctx, found
}

func finishLogout(t *testing.T, store session.Store, ctx context.Context, id string, found bool) {
	t.Helper()
	if found {
		if err := store.Destroy(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Write(ctx, session.NewID(), []byte(`{"token":"guest","data":{}}`), session.Write{}); err != nil {
		t.Fatal(err)
	}
}

// TestRotateWindowLogoutAcrossStores covers logout landing between the
// deferred Destroy of a regeneration and its replacement Write, for memory,
// SQLite and PostgreSQL, with logout loading the session before and after
// that Destroy.
func TestRotateWindowLogoutAcrossStores(t *testing.T) {
	for _, env := range rotateEnvs(t) {
		for _, loadedBefore := range []bool{true, false} {
			name := "logout loaded after destroy"
			if loadedBefore {
				name = "logout loaded before destroy"
			}
			t.Run(env.name+"/"+name, func(t *testing.T) {
				regenStore, base := env.factory()
				logoutStore, _ := env.factory()
				id := session.NewID()
				if err := base.Write(context.Background(), id, rotateUserPayload, session.Write{}); err != nil {
					t.Fatal(err)
				}
				var logoutCtx context.Context
				if loadedBefore {
					logoutCtx, _ = logoutRequest(t, logoutStore, id, false)
				}
				regenCtx, _ := rotateSnapshot(id, nil)
				if _, err := regenStore.Read(regenCtx, id); err != nil {
					t.Fatal(err)
				}
				if err := regenStore.Destroy(regenCtx, id); err != nil {
					t.Fatal(err)
				}
				var found bool
				if !loadedBefore {
					logoutCtx, found = logoutRequest(t, logoutStore, id, false)
				} else {
					found = true
				}
				finishLogout(t, logoutStore, logoutCtx, id, found)
				newID := session.NewID()
				if err := regenStore.Write(regenCtx, newID, rotateUserPayload, session.Write{}); err != nil {
					t.Fatal(err)
				}
				assertNoIdentity(t, env, []session.Store{base}, id, newID)
			})
		}
		// Logout that arrives after the rotation committed still carries the
		// old cookie. It must end the rotated successor.
		t.Run(env.name+"/logout after rotation with old cookie", func(t *testing.T) {
			regenStore, base := env.factory()
			logoutStore, _ := env.factory()
			id := session.NewID()
			if err := base.Write(context.Background(), id, rotateUserPayload, session.Write{}); err != nil {
				t.Fatal(err)
			}
			logoutCtx, _ := rotateSnapshot(id, nil)
			if _, err := logoutStore.Read(logoutCtx, id); err != nil {
				t.Fatal(err)
			}
			regenCtx, _ := rotateSnapshot(id, nil)
			if _, err := regenStore.Read(regenCtx, id); err != nil {
				t.Fatal(err)
			}
			if err := regenStore.Destroy(regenCtx, id); err != nil {
				t.Fatal(err)
			}
			newID := session.NewID()
			if err := regenStore.Write(regenCtx, newID, rotateUserPayload, session.Write{}); err != nil {
				t.Fatal(err)
			}
			if got, _ := base.Read(context.Background(), newID); got == nil {
				t.Fatal("rotation did not create the replacement session")
			}
			finishLogout(t, logoutStore, logoutCtx, id, true)
			assertNoIdentity(t, env, []session.Store{base}, id, newID)
		})
	}
}
