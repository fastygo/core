package meta

import (
	"context"
	"database/sql"
	"errors"
)

// AuthRoleWriter prepares authentication-store role updates before committing them.
type AuthRoleWriter func(ctx context.Context, username, role string) (PreparedAuthRole, error)

// PreparedAuthRole is an uncommitted change to authentication accounts.
type PreparedAuthRole interface {
	Commit() error
	Rollback() error
	Undo(ctx context.Context) error
}

// SetAuthRoleWriter connects panel role assignments to the authentication store.
func (s *Store) SetAuthRoleWriter(fn AuthRoleWriter) {
	s.authRoleWriter = fn
}

// PutUserSyncedIfMatch updates the panel role and the authentication role together.
// If either store rejects the change before committing, both changes are rolled back.
func (s *Store) PutUserSyncedIfMatch(ctx context.Context, username, name, role, match string) (string, error) {
	if s.authRoleWriter == nil {
		return s.PutUserIfMatch(ctx, username, name, role, match)
	}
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
		if match == "" || match != UserETag(username, curName, curRole) {
			return "", ErrPrecondition
		}
		if _, err := t.exec(ctx, "UPDATE users SET name = ?, role = ? WHERE username = ?", name, role, username); err != nil {
			return "", err
		}
	}
	auth, err := s.authRoleWriter(ctx, username, role)
	if err != nil {
		return "", err
	}
	defer auth.Rollback()
	if err := auth.Commit(); err != nil {
		return "", err
	}
	if err := t.Commit(); err != nil {
		return "", errors.Join(err, auth.Undo(context.WithoutCancel(ctx)))
	}
	return UserETag(username, name, role), nil
}

// AuthRoleAccounts returns authentication accounts when the appkit runtime connected them.
func (s *Store) AuthRoleAccounts(ctx context.Context) (bool, []AuthRoleAccount, error) {
	if s.authRoles == nil {
		return false, nil, nil
	}
	accounts, err := s.authRoles(ctx)
	return true, accounts, err
}

// RestoreAuthRoleAccounts restores authentication roles saved before a backup restore.
func (s *Store) RestoreAuthRoleAccounts(ctx context.Context, accounts []AuthRoleAccount) error {
	if s.authRoleRestore == nil {
		return nil
	}
	return s.authRoleRestore(ctx, accounts)
}

// SetAuthRoleRestore connects rollback of authentication roles.
func (s *Store) SetAuthRoleRestore(fn func(context.Context, []AuthRoleAccount) error) {
	s.authRoleRestore = fn
}

// SyncAuthUserRoles copies a restored panel role to the authentication store.
func (s *Store) SyncAuthUserRoles(ctx context.Context, username, role string) error {
	if s.authRoleWriter == nil {
		return nil
	}
	auth, err := s.authRoleWriter(ctx, username, role)
	if err != nil {
		return err
	}
	defer auth.Rollback()
	return auth.Commit()
}
