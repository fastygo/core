package appkit

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

func revokeRestoredAPITokens(ctx context.Context, dbPath string) error {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Errorf("open restored auth database: %w", err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'api_tokens'").Scan(&n); err != nil {
		return fmt.Errorf("inspect api_tokens: %w", err)
	}
	if n == 0 {
		return nil
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('api_tokens') WHERE name = 'revoked_at'").Scan(&n); err != nil {
		return fmt.Errorf("inspect api_tokens.revoked_at: %w", err)
	}
	if n == 0 {
		if _, err := db.ExecContext(ctx, "ALTER TABLE api_tokens ADD COLUMN revoked_at TEXT NULL"); err != nil {
			return fmt.Errorf("add api_tokens.revoked_at: %w", err)
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx, "UPDATE api_tokens SET revoked_at = ? WHERE revoked_at IS NULL OR revoked_at = ''", now); err != nil {
		return fmt.Errorf("revoke restored API tokens: %w", err)
	}
	return nil
}

func restoreTokenWarning(snapshot string) string {
	if snapshot == "" {
		snapshot = "unknown"
	}
	return "Snapshot time: " + snapshot + ". API token revocations made after the snapshot are lost: tokens revoked later are active again in the restored database. Pass --revoke-tokens to revoke every restored API token."
}
