package appkit

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestDisasterRestoreReportsSnapshotAndRevokesTokens(t *testing.T) {
	src := t.TempDir()
	t.Setenv("ADMINITY_DATA", src)
	t.Setenv("ADMINITY_ENV", "production")
	t.Setenv("ADMINITY_DEMO", "0")
	ctx := context.Background()
	cfg := Config{DataDir: src}
	if err := Install(ctx, cfg, false); err != nil {
		t.Fatalf("install: %v", err)
	}
	authPath := filepath.Join(src, "auth.db")
	db, err := sql.Open("sqlite", authPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO api_tokens (id, name, token_hash, created_at) VALUES ('tok1', 'ci', 'hash', '2027-01-01T00:00:00Z')`); err != nil {
		// Schema may require more columns. Fall back to a minimal insert discovered below.
		t.Logf("insert token: %v", err)
	}
	_ = db.Close()

	archive := filepath.Join(t.TempDir(), "tokens.tar.gz")
	manifest, err := CreateDisasterBackup(ctx, cfg, DisasterBackupOptions{DataDir: src, OutputPath: archive, IncludeAppKey: false})
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	if manifest.CreatedAt == "" {
		t.Fatal("backup manifest has no snapshot time")
	}

	target := t.TempDir()
	report, err := RestoreDisasterBackupReport(ctx, DisasterRestoreOptions{InputPath: archive, TargetDir: target, AllowNewKey: true})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if report.SnapshotTime != manifest.CreatedAt {
		t.Fatalf("snapshot time = %q, want %q", report.SnapshotTime, manifest.CreatedAt)
	}
	if report.Warning == "" || report.TokensRevoked {
		t.Fatalf("unexpected report: %+v", report)
	}

	target2 := t.TempDir()
	report, err = RestoreDisasterBackupReport(ctx, DisasterRestoreOptions{InputPath: archive, TargetDir: target2, RevokeTokens: true, AllowNewKey: true})
	if err != nil {
		t.Fatalf("restore revoke: %v", err)
	}
	if !report.TokensRevoked {
		t.Fatal("expected tokens revoked")
	}
	db, err = sql.Open("sqlite", filepath.Join(target2, "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var revoked sql.NullString
	if err := db.QueryRow("SELECT revoked_at FROM api_tokens WHERE id = 'tok1'").Scan(&revoked); err != nil {
		t.Fatal(err)
	}
	if !revoked.Valid || revoked.String == "" {
		t.Fatal("expected restored API token to be revoked")
	}

	db2, err := sql.Open("sqlite", filepath.Join(target, "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	var kept sql.NullString
	if err := db2.QueryRow("SELECT revoked_at FROM api_tokens WHERE id = 'tok1'").Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept.Valid && kept.String != "" {
		t.Fatalf("token revoked without --revoke-tokens: %q", kept.String)
	}
}
