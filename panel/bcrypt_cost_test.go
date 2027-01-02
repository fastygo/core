package panel_test

import (
	"context"
	"database/sql"
	"testing"
)

var lowCostHashes = map[string]string{
	"admin@123":       "$2y$04$6wXUAQDAQHjQ6BB.zza7QOYgGS3kIj.Buso/.in9Wm/1A2xhu2FV.",
	"second-pass-123": "$2y$04$ZMxKEZ4AiJDZCoTUypu/SujyLXM4YIh3n5ysGB8xklw.zwUrj.M4O",
	"editor@123":      "$2y$04$Vte.8VWtbUoOsDDhMozFfuAU4wzmKcvUG7yguedIAhXUEi1Q6AW/G",
	"viewer@123":      "$2y$04$es69HBhaSj0gXZNeP54ABuz5qZb/ZpdKpuj4JGp6zFaKZON8TEble",
	"other-pass-123":  "$2y$04$z.NcueLU3idBijZmolIICehH2Ozkx36FWiN7XgYn0vJR.1etngzyK",
}

func seedLowCostAdmin(t testing.TB, db *sql.DB) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), "INSERT INTO users (id, email, name, role, provider, password_hash, created_at, updated_at) VALUES (?, ?, ?, 'admin', 'local', ?, ?, ?)",
		"01TESTLOWCOSTADMIN000000001", "admin@localhost", "admin", lowCostHashes["admin@123"], "2027-01-01T00:00:00Z", "2027-01-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
}

func lowerPasswordCost(t testing.TB, db *sql.DB, email, password string) {
	t.Helper()
	hash, ok := lowCostHashes[password]
	if !ok {
		return
	}
	if _, err := db.ExecContext(context.Background(), "UPDATE users SET password_hash = ? WHERE email = ?", hash, email); err != nil {
		t.Fatal(err)
	}
}
