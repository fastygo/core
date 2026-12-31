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
		`CREATE TABLE adminity_panel_roles (name TEXT PRIMARY KEY, label TEXT NOT NULL, grants TEXT NOT NULL)`,
		`INSERT INTO adminity_panel_roles VALUES ('editor', 'Editor', '[]')`,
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
	roles, err := s.Roles(ctx)
	if err != nil || len(roles) == 0 {
		t.Fatalf("legacy roles not preserved: %+v, %v", roles, err)
	}
	var legacy bool
	if err := db.QueryRow(`SELECT to_regclass(current_schema() || '.adminity_panel_roles') IS NOT NULL`).Scan(&legacy); err != nil || legacy {
		t.Fatalf("legacy table still present: %v, %v", legacy, err)
	}
}
