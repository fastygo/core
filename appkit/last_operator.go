package appkit

import (
	"context"
	"errors"
	"fmt"

	"github.com/fastygo/core/meta"
)

func (a *authStore) operatorAccounts(ctx context.Context) ([]meta.AuthRoleAccount, error) {
	users, err := a.roleUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]meta.AuthRoleAccount, 0, len(users))
	for _, u := range users {
		out = append(out, meta.AuthRoleAccount{ID: u.id, Username: u.username, Email: u.email, Role: u.role})
	}
	return out, nil
}

func cliLastOperatorError(username string) error {
	return fmt.Errorf("cannot remove the ops role from user %s: this user is the last platform operator; grant ops to another user first, or pass --force", username)
}

// BeginUserUpsert locks and validates a CLI create-or-update user operation.
// The caller must release the lock after writing both user stores.
func (rt *Runtime) BeginUserUpsert(ctx context.Context, email, username, role string, force bool) (func(), error) {
	ctx, release, err := rt.Meta.LockOperatorChanges(ctx)
	if err != nil {
		return nil, err
	}
	if !force {
		err = rt.Meta.CheckOperatorChange(ctx, nil, func(o *meta.OperatorState) {
			accounts := o.AuthAccounts()
			found := false
			for i := range accounts {
				if accounts[i].Email == email {
					accounts[i].Username = username
					accounts[i].Role = role
					found = true
					break
				}
			}
			if !found {
				accounts = append(accounts, meta.AuthRoleAccount{Username: username, Email: email, Role: role})
			}
			o.SetAuthAccounts(accounts)
			o.SetPanelUser(username, role)
		})
		if err != nil {
			release()
			if errors.Is(err, meta.ErrLastOperator) {
				return nil, cliLastOperatorError(username)
			}
			return nil, err
		}
	}
	return release, nil
}
