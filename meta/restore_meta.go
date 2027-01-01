package meta

import (
	"context"
	"strings"
	"time"
)

// DeleteUser removes a user entry from the panel users table.
func (s *Store) DeleteUser(ctx context.Context, username string) error {
	_, err := s.exec(ctx, "DELETE FROM users WHERE username = ?", username)
	return err
}

// DeleteProfile removes a user profile entry.
func (s *Store) DeleteProfile(ctx context.Context, username string) error {
	_, err := s.exec(ctx, "DELETE FROM profiles WHERE username = ?", username)
	return err
}

// ReplaceAppSettings atomically replaces all application settings for a tenant.
func (s *Store) ReplaceAppSettings(ctx context.Context, tenantID string, values map[string]string) error {
	tid := normTenant(tenantID)
	t, err := s.beginTx(ctx)
	if err != nil {
		return err
	}
	defer t.Rollback()
	if _, err := t.exec(ctx, "DELETE FROM app_settings WHERE tenant_id = ?", tid); err != nil {
		return err
	}
	now := time.Now().Unix()
	for k, v := range values {
		if strings.TrimSpace(k) == "" {
			continue
		}
		if _, err := t.exec(ctx,
			"INSERT INTO app_settings (tenant_id, key, value, updated_at) VALUES (?, ?, ?, ?)",
			tid, k, v, now); err != nil {
			return err
		}
	}
	return t.Commit()
}
