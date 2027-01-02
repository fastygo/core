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

func openInstance(t *testing.T, url string, driver db.Driver) *mergingSessionStore {
	t.Helper()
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
	return &mergingSessionStore{Store: base, sql: sqlStore}
}

func TestTwoInstancesCompareAndSwap(t *testing.T) {
	type target struct {
		name   string
		url    string
		driver db.Driver
		raw    *sql.DB
	}
	var targets []target
	path := filepath.Join(t.TempDir(), "sessions.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	if _, err := raw.Exec("CREATE TABLE sessions (id TEXT PRIMARY KEY, user_id TEXT NULL, ip_address TEXT NULL, user_agent TEXT NULL, payload TEXT NOT NULL, last_activity TIMESTAMP NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	targets = append(targets, target{name: "sqlite", url: "sqlite://" + path, driver: sqlite.Driver, raw: raw})

	if dsn := os.Getenv("CORE_TEST_POSTGRES_DSN"); dsn != "" {
		pg, err := sql.Open("pgx", dsn)
		if err != nil {
			t.Fatal(err)
		}
		schema := fmt.Sprintf("multi_%d", time.Now().UnixNano())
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
		targets = append(targets, target{name: "postgres", url: dsn + "&search_path=" + schema, driver: postgres.Driver, raw: pg})
	}

	for _, tg := range targets {
		t.Run(tg.name, func(t *testing.T) {
			a := openInstance(t, tg.url, tg.driver)
			b := openInstance(t, tg.url, tg.driver)
			id := session.NewID()
			initial := session.New(id, nil)
			initial.Put("panel.tenant", "acme")
			if err := a.Store.Write(context.Background(), id, initial.Encode(), session.Write{}); err != nil {
				t.Fatal(err)
			}

			ctxA, _ := rotateSnapshot(id, nil)
			loadedA, err := a.Read(ctxA, id)
			if err != nil {
				t.Fatal(err)
			}
			ctxB, _ := rotateSnapshot(id, nil)
			if _, err := b.Read(ctxB, id); err != nil {
				t.Fatal(err)
			}
			_ = loadedA

			confirm := session.New(id, loadedA)
			confirm.Put("auth.password_confirmed_at", "confirmed")
			if err := a.Write(ctxA, id, confirm.Encode(), session.Write{Existing: true}); err != nil {
				t.Fatal(err)
			}

			stale := session.New(id, loadedA)
			stale.Put("panel.name", "Admin")
			if err := b.Write(ctxB, id, stale.Encode(), session.Write{Existing: true}); err != nil {
				t.Fatal(err)
			}

			got, err := a.Store.Read(context.Background(), id)
			if err != nil || got == nil {
				t.Fatalf("read merged session: %v", err)
			}
			saved := session.New(id, got)
			if v, _ := saved.Value[string]("auth.password_confirmed_at"); v != "confirmed" {
				t.Fatalf("second instance overwrote password confirmation: %s", got)
			}
			if v, _ := saved.Value[string]("panel.name"); v != "Admin" {
				t.Fatalf("second instance lost its own change: %s", got)
			}
		})
	}
}
