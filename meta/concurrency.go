package meta

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
)

// ErrPrecondition is returned when a conditional role or user update does not match the stored state.
var ErrPrecondition = errors.New("precondition failed")

// RoleETag is the entity tag of a role's current label and grants.
func RoleETag(r Role) string {
	grants := map[string][]string{}
	for k, ops := range r.Grants {
		cp := append([]string(nil), ops...)
		sort.Strings(cp)
		grants[k] = cp
	}
	b, _ := json.Marshal(struct {
		Name   string              `json:"name"`
		Label  string              `json:"label"`
		Grants map[string][]string `json:"grants"`
	}{r.Name, r.Label, grants})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

// UserETag is the entity tag of a panel user's current name and roles.
func UserETag(username, name, role string) string {
	b, _ := json.Marshal([]string{username, name, JoinRoles(SplitRoles(role))})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

func (t *tx) queryRow(ctx context.Context, q string, args ...any) *sql.Row {
	return t.Tx.QueryRowContext(ctx, t.s.rewrite(q), args...)
}

func lockSuffix(s *Store) string {
	if s.dialect == "postgres" {
		return " FOR UPDATE"
	}
	return ""
}

// PutRoleChecked creates or replaces a role with optimistic concurrency.
// match is the entity tag the client loaded, "*", or "" when the client sent none.
// An existing role is only replaced when match equals its current tag.
// A missing role is created unless match names a specific tag.
// It returns the tag of the stored role.
func (s *Store) PutRoleChecked(ctx context.Context, r Role, match string) (string, error) {
	if r.Grants == nil {
		r.Grants = map[string][]string{}
	}
	g, err := json.Marshal(r.Grants)
	if err != nil {
		return "", err
	}
	t, err := s.beginTx(ctx)
	if err != nil {
		return "", err
	}
	defer t.Rollback()
	var label, grants string
	err = t.queryRow(ctx, "SELECT label, grants FROM roles WHERE name = ?"+lockSuffix(s), r.Name).Scan(&label, &grants)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if match != "" && match != "*" {
			return "", ErrPrecondition
		}
		if _, err := t.exec(ctx, "INSERT INTO roles (name, label, grants) VALUES (?, ?, ?)", r.Name, r.Label, string(g)); err != nil {
			return "", err
		}
	case err != nil:
		return "", err
	default:
		var cur Role
		cur.Name, cur.Label = r.Name, label
		if err := json.Unmarshal([]byte(grants), &cur.Grants); err != nil {
			return "", err
		}
		// "*" is refused for an existing role: it would let a stale page skip the comparison.
		if match == "" || match != RoleETag(cur) {
			return "", ErrPrecondition
		}
		if _, err := t.exec(ctx, "UPDATE roles SET label = ?, grants = ? WHERE name = ?", r.Label, string(g), r.Name); err != nil {
			return "", err
		}
	}
	if err := t.Commit(); err != nil {
		return "", err
	}
	return RoleETag(r), nil
}

// PutUserIfMatch assigns a name and roles to a panel user with optimistic concurrency,
// with the same match rules as PutRoleChecked. It returns the tag of the stored user.
func (s *Store) PutUserIfMatch(ctx context.Context, username, name, role, match string) (string, error) {
	t, err := s.beginTx(ctx)
	if err != nil {
		return "", err
	}
	defer t.Rollback()
	var curName, curRole string
	err = t.queryRow(ctx, "SELECT name, role FROM users WHERE username = ?"+lockSuffix(s), username).Scan(&curName, &curRole)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if match != "" && match != "*" {
			return "", ErrPrecondition
		}
		if _, err := t.exec(ctx, "INSERT INTO users (username, name, role) VALUES (?, ?, ?)", username, name, role); err != nil {
			return "", err
		}
	case err != nil:
		return "", err
	default:
		// "*" is refused for an existing user: it would let a stale page skip the comparison.
		if match == "" || match != UserETag(username, curName, curRole) {
			return "", ErrPrecondition
		}
		if _, err := t.exec(ctx, "UPDATE users SET name = ?, role = ? WHERE username = ?", name, role, username); err != nil {
			return "", err
		}
	}
	if err := t.Commit(); err != nil {
		return "", err
	}
	return UserETag(username, name, role), nil
}

// DeleteRoleChecked deletes a role only when match equals its current entity tag.
// It returns ErrNotFound when the role does not exist.
func (s *Store) DeleteRoleChecked(ctx context.Context, name, match string) error {
	t, err := s.beginTx(ctx)
	if err != nil {
		return err
	}
	defer t.Rollback()
	var label, grants string
	err = t.queryRow(ctx, "SELECT label, grants FROM roles WHERE name = ?"+lockSuffix(s), name).Scan(&label, &grants)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	var cur Role
	cur.Name, cur.Label = name, label
	if err := json.Unmarshal([]byte(grants), &cur.Grants); err != nil {
		return err
	}
	if match == "" || match != RoleETag(cur) {
		return ErrPrecondition
	}
	if _, err := t.exec(ctx, "DELETE FROM roles WHERE name = ?", name); err != nil {
		return err
	}
	return t.Commit()
}
