package panel

import (
	"context"
	"database/sql"
	"testing"
)

func lowerInternalPasswordCost(t testing.TB, db *sql.DB) {
	t.Helper()
	const hash = "$2y$04$6wXUAQDAQHjQ6BB.zza7QOYgGS3kIj.Buso/.in9Wm/1A2xhu2FV."
	if _, err := db.ExecContext(context.Background(), "UPDATE users SET password_hash = ? WHERE email = ?", hash, "admin@localhost"); err != nil {
		t.Fatal(err)
	}
}

func seedLowCostInternalAdmin(t testing.TB, db *sql.DB) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), "INSERT INTO users (id, email, name, role, provider, password_hash, created_at, updated_at) VALUES (?, ?, ?, 'admin', 'local', ?, ?, ?)",
		"01TESTLOWCOSTADMIN000000001", "admin@localhost", "admin", "$2y$04$6wXUAQDAQHjQ6BB.zza7QOYgGS3kIj.Buso/.in9Wm/1A2xhu2FV.", "2027-01-01T00:00:00Z", "2027-01-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
}
