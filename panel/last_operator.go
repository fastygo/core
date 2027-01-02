package panel

import (
	"context"
	"slices"
	"strings"

	"github.com/fastygo/core/meta"
)

func (p *Panel) checkOperatorChange(ctx context.Context, edit func(*meta.OperatorState)) error {
	var fallback meta.AuthRoleReader
	if p.cfg.Users != nil {
		fallback = func(ctx context.Context) ([]meta.AuthRoleAccount, error) {
			users, err := p.cfg.Users.ListUsers(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]meta.AuthRoleAccount, 0, len(users))
			for _, u := range users {
				username := u.Name
				if username == "" {
					username = u.Email
				}
				out = append(out, meta.AuthRoleAccount{ID: u.ID, Username: username, Email: u.Email, Role: u.Role})
			}
			return out, nil
		}
	}
	return p.meta.CheckOperatorChange(ctx, fallback, edit)
}

// checkRestoreOperators verifies that restoring archived users leaves a platform operator.
func (p *Panel) checkRestoreOperators(ctx context.Context, tid string, bk backupFile) error {
	scoped := p.cfg.Tenancy != nil && p.cfg.Tenancy.Of != nil
	existingUsers, err := p.meta.Users(ctx)
	if err != nil {
		return err
	}
	userByName := map[string]bool{}
	for _, u := range existingUsers {
		userByName[strings.ToLower(u["username"])] = true
	}
	profiles, err := p.meta.Profiles(ctx)
	if err != nil {
		return err
	}
	installEmail := p.installationEmails(ctx, profiles)
	knownAccount := p.installationAccounts(ctx)
	for _, pr := range profiles {
		knownAccount[membershipKey(pr.Username)] = true
	}
	return p.checkOperatorChange(ctx, func(o *meta.OperatorState) {
		for _, u := range bk.Panel.Users {
			username := u["username"]
			exists := userByName[strings.ToLower(username)]
			if scoped {
				key := membershipKey(username)
				allowed := false
				if exists || knownAccount[key] {
					allowed = p.sessionInTenant(ctx, tid, username, installEmail[key])
				} else {
					allowed = p.sessionInTenant(ctx, tid, username, "")
				}
				if !allowed || exists {
					continue
				}
			}
			o.SetPanelUser(username, u["role"])
		}
	})
}

func roleListRemovesOps(roles []string) bool {
	return !slices.Contains(roles, RoleOps)
}
