package meta

import (
	"context"
	"database/sql"
	"errors"
)

// RevokeUserRole removes one role from a panel user without changing their display name.
// If no roles remain, the user becomes a viewer. An empty updated role is never stored,
// because an empty assignment falls back to the authentication store.
func (s *Store) RevokeUserRole(ctx context.Context, username, role string) (string, error) {
	t, err := s.beginTx(ctx)
	if err != nil {
		return "", err
	}
	defer t.Rollback()
	var current string
	err = t.queryRow(ctx, "SELECT role FROM users WHERE username = ?"+lockSuffix(s), username).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	next, changed := WithoutRole(current, role)
	if changed {
		if _, err := t.exec(ctx, "UPDATE users SET role = ? WHERE username = ?", next, username); err != nil {
			return "", err
		}
	}
	if err := t.Commit(); err != nil {
		return "", err
	}
	return next, nil
}

// WithoutRole returns roleStr with role removed.
func WithoutRole(roleStr, role string) (string, bool) {
	var rest []string
	changed := false
	for _, r := range SplitRoles(roleStr) {
		if r == role {
			changed = true
			continue
		}
		rest = append(rest, r)
	}
	if !changed {
		return roleStr, false
	}
	if len(rest) == 0 {
		return "viewer", true
	}
	return JoinRoles(rest), true
}
