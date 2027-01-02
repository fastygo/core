package meta_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fastygo/core/meta"
)

func TestMigrateOpsRoleIdempotent(t *testing.T) {
	ctx := context.Background()
	store, err := meta.Open(ctx, filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Simulate a pre-split installation: admin/editor/viewer roles, no ops role, legacy admin user.
	if err := store.PutRole(ctx, meta.Role{Name: "admin", Label: "Admin", Grants: map[string][]string{"*": {"*"}}}); err != nil {
		t.Fatal(err)
	}
	if err := store.PutUser(ctx, "legacy_boss", "Legacy Boss", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := store.PutUser(ctx, "alice", "Alice", "editor"); err != nil {
		t.Fatal(err)
	}

	upgraded, err := store.MigrateOpsRole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(upgraded, []string{"legacy_boss"}) {
		t.Fatalf("upgraded = %v, want [legacy_boss]", upgraded)
	}
	bossRole, err := store.UserRole(ctx, "legacy_boss")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(meta.SplitRoles(bossRole), "ops") || !slices.Contains(meta.SplitRoles(bossRole), "admin") {
		t.Fatalf("legacy_boss role = %q, want both ops and admin", bossRole)
	}
	aliceRole, err := store.UserRole(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if aliceRole != "editor" {
		t.Fatalf("alice role = %q, want editor", aliceRole)
	}

	// Add a new org-scoped admin AFTER migration and run MigrateOpsRole again:
	// it must be a no-op so new org admins are never promoted to ops.
	if err := store.PutUser(ctx, "org_owner", "Org Owner", "admin"); err != nil {
		t.Fatal(err)
	}
	upgraded2, err := store.MigrateOpsRole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(upgraded2) != 0 {
		t.Fatalf("second migration upgraded %v, want none", upgraded2)
	}
	orgRole, err := store.UserRole(ctx, "org_owner")
	if err != nil {
		t.Fatal(err)
	}
	if orgRole != "admin" {
		t.Fatalf("org_owner role = %q, want admin only", orgRole)
	}
}
