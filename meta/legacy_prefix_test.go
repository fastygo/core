package meta_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/fastygo/core/meta"
)

func TestLegacyAdminityPrefixIsRenamed(t *testing.T) {
	dsn := PostgresDSN(t)
	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE adminity_panel_sessions (token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL, username TEXT NOT NULL, name TEXT NOT NULL, role TEXT NOT NULL, provider TEXT NOT NULL, impersonator TEXT NOT NULL DEFAULT '', tenant_id TEXT NOT NULL DEFAULT '', csrf TEXT NOT NULL, created_at BIGINT NOT NULL, expires_at BIGINT NOT NULL)`,
		`INSERT INTO adminity_panel_sessions VALUES ('h1', 'u1', 'admin', 'Admin', 'admin', 'dev', '', 'default', 'c', 1, 4102444800)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s, err := meta.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Session(ctx, "h1")
	if err != nil || got.Username != "admin" {
		t.Fatalf("legacy session not preserved: %+v, %v", got, err)
	}
	var legacy bool
	if err := db.QueryRow(`SELECT to_regclass(current_schema() || '.adminity_panel_sessions') IS NOT NULL`).Scan(&legacy); err != nil || legacy {
		t.Fatalf("legacy table still present: %v, %v", legacy, err)
	}
}
