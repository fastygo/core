package meta

import (
	"context"
	"slices"
	"time"
)

// OpsRoleMigration is the meta_migrations key for the one-time upgrade from the
// single admin role to the split ops (platform operator) + admin (organization owner) roles.
const OpsRoleMigration = "ops_role_split_v1"

// HasMigration reports whether a named migration has already been recorded in meta_migrations.
func (s *Store) HasMigration(ctx context.Context, key string) (bool, error) {
	if _, err := s.exec(ctx, "CREATE TABLE IF NOT EXISTS meta_migrations (name TEXT PRIMARY KEY, applied_at BIGINT NOT NULL)"); err != nil {
		return false, err
	}
	var n int
	err := s.queryRow(ctx, "SELECT COUNT(*) FROM meta_migrations WHERE name = ?", key).Scan(&n)
	return n > 0, err
}

// MarkMigration records a named migration as applied in meta_migrations.
func (s *Store) MarkMigration(ctx context.Context, key string) error {
	if _, err := s.exec(ctx, "CREATE TABLE IF NOT EXISTS meta_migrations (name TEXT PRIMARY KEY, applied_at BIGINT NOT NULL)"); err != nil {
		return err
	}
	_, err := s.exec(ctx, "INSERT INTO meta_migrations (name, applied_at) VALUES (?, ?) ON CONFLICT (name) DO NOTHING", key, time.Now().Unix())
	return err
}

// MigrateOpsRole performs the idempotent upgrade migration for existing installations:
// it ensures the "ops" platform operator role exists, grants "ops" to every existing
// user who currently has "admin" (so no operator loses access on upgrade), and records
// OpsRoleMigration in meta_migrations so subsequent starts do not promote newly created
// organization-scoped admins.
func (s *Store) MigrateOpsRole(ctx context.Context) ([]string, error) {
	done, err := s.HasMigration(ctx, OpsRoleMigration)
	if err != nil || done {
		return nil, err
	}
	roles, err := s.Roles(ctx)
	if err != nil {
		return nil, err
	}
	hasOpsRole := false
	for _, r := range roles {
		if r.Name == "ops" {
			hasOpsRole = true
			break
		}
	}
	if !hasOpsRole {
		if err := s.PutRole(ctx, Role{
			Name:   "ops",
			Label:  "Platform Operator",
			Grants: map[string][]string{"*": {"*"}},
		}); err != nil {
			return nil, err
		}
	}
	users, err := s.Users(ctx)
	if err != nil {
		return nil, err
	}
	var upgraded []string
	for _, u := range users {
		parts := SplitRoles(u["role"])
		if slices.Contains(parts, "admin") && !slices.Contains(parts, "ops") {
			next := JoinRoles(append([]string{"ops"}, parts...))
			if err := s.PutUser(ctx, u["username"], u["name"], next); err != nil {
				return nil, err
			}
			upgraded = append(upgraded, u["username"])
		}
	}
	if err := s.MarkMigration(ctx, OpsRoleMigration); err != nil {
		return nil, err
	}
	return upgraded, nil
}
