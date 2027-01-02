package appkit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	fgauth "github.com/fastygo/auth"
	"github.com/fastygo/core/meta"
)

type preparedAuthRole struct {
	auth     *authStore
	tx       *sql.Tx
	release  func()
	previous []meta.AuthRoleAccount
	role     string
}

func (a *authStore) roleQuery() string {
	if a.dialect == fgauth.Postgres {
		return "UPDATE users SET role = $1 WHERE id = $2"
	}
	return "UPDATE users SET role = ? WHERE id = ?"
}

func (a *authStore) prepareUserRole(ctx context.Context, username, role string) (meta.PreparedAuthRole, error) {
	accounts, err := a.operatorAccounts(ctx)
	if err != nil {
		return nil, err
	}
	p := &preparedAuthRole{auth: a, role: role, release: func() {}}
	for _, account := range accounts {
		if account.Username == username && account.Role != role {
			p.previous = append(p.previous, account)
		}
	}
	if len(p.previous) == 0 {
		return p, nil
	}
	release, err := EnterWriteGate(ctx)
	if err != nil {
		return nil, err
	}
	p.release = release
	p.tx, err = a.db.BeginTx(ctx, nil)
	if err != nil {
		release()
		return nil, err
	}
	q := "UPDATE users SET role = ? WHERE id = ? AND role = ?"
	if a.dialect == fgauth.Postgres {
		q = "UPDATE users SET role = $1 WHERE id = $2 AND role = $3"
	}
	for _, account := range p.previous {
		res, err := p.tx.ExecContext(ctx, q, role, account.ID, account.Role)
		if err != nil {
			_ = p.Rollback()
			return nil, err
		}
		n, err := res.RowsAffected()
		if err == nil && n != 1 {
			err = fmt.Errorf("user %s changed concurrently; try again", username)
		}
		if err != nil {
			_ = p.Rollback()
			return nil, err
		}
	}
	return p, nil
}

func (p *preparedAuthRole) Commit() error {
	if p.tx == nil {
		return nil
	}
	err := p.tx.Commit()
	p.release()
	return err
}

func (p *preparedAuthRole) Rollback() error {
	defer p.release()
	if p.tx == nil {
		return nil
	}
	err := p.tx.Rollback()
	if errors.Is(err, sql.ErrTxDone) {
		return nil
	}
	return err
}

// Undo restores authentication roles if the panel transaction fails to commit.
func (p *preparedAuthRole) Undo(ctx context.Context) error {
	if len(p.previous) == 0 {
		return nil
	}
	release, err := EnterWriteGate(ctx)
	if err != nil {
		return err
	}
	defer release()
	tx, err := p.auth.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, account := range p.previous {
		if _, err := tx.ExecContext(ctx, p.auth.roleQuery(), account.Role, account.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (a *authStore) restoreUserRoles(ctx context.Context, saved []meta.AuthRoleAccount) error {
	current, err := a.operatorAccounts(ctx)
	if err != nil {
		return err
	}
	byID := make(map[string]string, len(current))
	for _, c := range current {
		byID[c.ID] = c.Role
	}
	var changed []meta.AuthRoleAccount
	for _, s := range saved {
		if role, ok := byID[s.ID]; ok && role != s.Role {
			changed = append(changed, s)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	release, err := EnterWriteGate(ctx)
	if err != nil {
		return err
	}
	defer release()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, s := range changed {
		if _, err := tx.ExecContext(ctx, a.roleQuery(), s.Role, s.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
