package panel_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fastygo/server/pkg/ports"
	"github.com/fastygo/server/pkg/store/factory"

	"github.com/fastygo/core/meta"

	_ "github.com/jackc/pgx/v5/stdlib"
)

var schemaSeq atomic.Int64

// testPostgresDSN returns a DSN for a fresh PostgreSQL schema, or "" when the suite runs on SQLite.
func testPostgresDSN(t testing.TB) string {
	base := os.Getenv("CORE_TEST_POSTGRES_DSN")
	if base == "" || os.Getenv("CORE_TEST_DB") != "postgres" {
		return ""
	}
	schema := fmt.Sprintf("p_%d_%d", time.Now().UnixNano(), schemaSeq.Add(1))
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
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

// openCore opens the core store for the database selected by CORE_TEST_DB.
func openCore(t testing.TB) ports.Store {
	t.Helper()
	dsn := "sqlite://" + t.TempDir() + "/core.db"
	if pg := testPostgresDSN(t); pg != "" {
		dsn = pg
	}
	st, err := factory.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// openMeta opens the panel store on the same database engine as the core store.
func openMeta(t testing.TB, sqlitePath string) *meta.Store {
	t.Helper()
	ctx := context.Background()
	var m *meta.Store
	var err error
	if pg := testPostgresDSN(t); pg != "" {
		m, err = meta.OpenDSN(ctx, pg)
	} else {
		m, err = meta.Open(ctx, sqlitePath)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	return m
}
