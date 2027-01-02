package appkit

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"

	fgauth "github.com/fastygo/auth"
	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
	"go.laravel.com/console"
)

type authRoleUser struct {
	id, username, email, role string
}

type roleUser struct {
	username  string
	email     []string
	role      string
	hasMeta   bool
	metaName  string
	authUsers []authRoleUser
}

func (a *authStore) roleUsers(ctx context.Context) ([]authRoleUser, error) {
	// Do not select encrypted two-factor columns: CLI commands run before the
	// application encryption scope exists.
	rows, err := a.db.QueryContext(ctx, "SELECT id, name, email, role FROM users ORDER BY name, email")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []authRoleUser
	for rows.Next() {
		var u authRoleUser
		if err := rows.Scan(&u.id, &u.username, &u.email, &u.role); err != nil {
			return nil, err
		}
		if u.username == "" {
			u.username = u.email
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// roleUsers resolves effective roles the same way as requests: the panel
// assignment wins, and the authentication store is the fallback.
func (rt *Runtime) roleUsers(ctx context.Context) ([]*roleUser, error) {
	users, err := rt.Meta.Users(ctx)
	if err != nil {
		return nil, err
	}
	byName := map[string]*roleUser{}
	for _, u := range users {
		byName[u["username"]] = &roleUser{username: u["username"], role: u["role"], hasMeta: true, metaName: u["name"]}
	}
	if rt.auth != nil {
		authUsers, err := rt.auth.roleUsers(ctx)
		if err != nil {
			return nil, err
		}
		for _, a := range authUsers {
			u := byName[a.username]
			if u == nil {
				u = &roleUser{username: a.username, role: a.role}
				byName[a.username] = u
			} else if u.role == "" {
				u.role = a.role
			}
			u.authUsers = append(u.authUsers, a)
			if a.email != "" {
				u.email = append(u.email, a.email)
			}
		}
	}
	out := make([]*roleUser, 0, len(byName))
	for _, u := range byName {
		// Panel seeding creates role assignments named admin, editor and viewer.
		// Only count them when an authentication account exists, unless the
		// runtime has no authentication store.
		if rt.auth != nil && len(u.authUsers) == 0 {
			continue
		}
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].username < out[j].username })
	return out, nil
}

func (rt *Runtime) opsUsers(ctx context.Context) ([]*roleUser, error) {
	users, err := rt.roleUsers(ctx)
	if err != nil {
		return nil, err
	}
	var out []*roleUser
	for _, u := range users {
		if panel.IsOps(u.role) {
			out = append(out, u)
		}
	}
	return out, nil
}

func (rt *Runtime) warnMultipleOps(ctx context.Context, logger *slog.Logger) {
	users, err := rt.opsUsers(ctx)
	if err != nil {
		logger.Warn(fmt.Sprintf("Could not count platform operators: %v. Run %s:ops:list to review them.", err, rt.Config.appName()))
		return
	}
	if len(users) > 1 {
		logger.Warn(fmt.Sprintf("%d users hold the ops platform operator role; run %s:ops:list to review them and %s:user:revoke-role to remove unnecessary access.", len(users), rt.Config.appName(), rt.Config.appName()))
	}
}

func openRoleCommandStores(ctx context.Context, cfg Config) (*Runtime, error) {
	rt, err := OpenStores(ctx, cfg)
	if err != nil {
		return nil, err
	}
	// Apply a pending upgrade first so a later server start cannot undo a revocation.
	if err := rt.migrateAuthOpsIfNeeded(ctx); err != nil {
		_ = rt.Close()
		return nil, err
	}
	roles, err := rt.Meta.Roles(ctx)
	if err == nil && len(roles) > 0 {
		_, err = rt.Meta.MigrateOpsRole(ctx)
	}
	if err != nil {
		_ = rt.Close()
		return nil, err
	}
	return rt, nil
}

type opsListCmd struct {
	cfg Config
}

func (c *opsListCmd) Name() string { return c.cfg.appName() + ":ops:list" }
func (*opsListCmd) Description() string {
	return "List all users holding the ops platform operator role"
}

func (c *opsListCmd) Run(ctx context.Context, out *console.Console) error {
	rt, err := openRoleCommandStores(ctx, c.cfg)
	if err != nil {
		return err
	}
	defer rt.Close()
	users, err := rt.opsUsers(ctx)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(users))
	for _, u := range users {
		rows = append(rows, []string{u.username, strings.Join(u.email, ", "), u.role})
	}
	if len(rows) > 0 {
		out.Table([]string{"Username", "Email", "Roles"}, rows)
	}
	out.Linef("%d user(s) hold the ops role.", len(users))
	return nil
}

type revokeRoleCmd struct {
	cfg      Config
	username string
	role     string
	force    bool
}

func (c *revokeRoleCmd) Name() string { return c.cfg.appName() + ":user:revoke-role" }
func (*revokeRoleCmd) Description() string {
	return "Remove one role from a user without changing their password: --username, --role"
}
func (c *revokeRoleCmd) Flags(fs *flag.FlagSet) {
	fs.StringVar(&c.username, "username", "", "username whose role is revoked")
	fs.StringVar(&c.role, "role", "", "role to revoke, for example ops")
	fs.BoolVar(&c.force, "force", false, "allow removing ops from the last platform operator")
}

func (c *revokeRoleCmd) Run(ctx context.Context, out *console.Console) error {
	username := strings.TrimSpace(c.username)
	role := strings.TrimSpace(c.role)
	if username == "" {
		return errors.New("--username is required")
	}
	if role == "" {
		return errors.New("--role is required")
	}
	if strings.Contains(role, ",") {
		return errors.New("--role accepts one role")
	}
	rt, err := openRoleCommandStores(ctx, c.cfg)
	if err != nil {
		return err
	}
	defer rt.Close()

	ctx, unlock, err := rt.Meta.LockOperatorChanges(ctx)
	if err != nil {
		return err
	}
	defer unlock()

	var target *roleUser
	users, err := rt.roleUsers(ctx)
	if err != nil {
		return err
	}
	for _, u := range users {
		if u.username == username {
			target = u
			break
		}
	}
	// Also allow revoking a role assignment that has no authentication account.
	if target == nil {
		metaUsers, err := rt.Meta.Users(ctx)
		if err != nil {
			return err
		}
		for _, u := range metaUsers {
			if u["username"] == username {
				target = &roleUser{username: username, role: u["role"], hasMeta: true, metaName: u["name"]}
			}
		}
	}
	if target == nil {
		return fmt.Errorf("unknown user: %s", username)
	}

	changed := slices.Contains(meta.SplitRoles(target.role), role)
	if role == panel.RoleOps && !c.force {
		err := rt.Meta.CheckOperatorChange(ctx, nil, func(o *meta.OperatorState) {
			nextChanged := changed
			accounts := o.AuthAccounts()
			for i := range accounts {
				if accounts[i].Username != username {
					continue
				}
				next, removed := meta.WithoutRole(accounts[i].Role, role)
				if removed {
					accounts[i].Role = next
					nextChanged = true
				}
			}
			o.SetAuthAccounts(accounts)
			if current, ok := o.PanelRole(username); target.hasMeta && ok && current != "" {
				next, _ := meta.WithoutRole(current, role)
				o.SetPanelUser(username, next)
			} else if nextChanged {
				next, _ := meta.WithoutRole(target.role, role)
				o.SetPanelUser(username, next)
			}
		})
		if errors.Is(err, meta.ErrLastOperator) {
			return cliLastOperatorError(username)
		}
		if err != nil {
			return err
		}
	}
	// Update the fallback store first so a partial failure cannot restore the role.
	if rt.auth != nil {
		release, err := EnterWriteGate(ctx)
		if err != nil {
			return err
		}
		q := "UPDATE users SET role = ? WHERE id = ? AND role = ?"
		if rt.auth.dialect == fgauth.Postgres {
			q = "UPDATE users SET role = $1 WHERE id = $2 AND role = $3"
		}
		var updateErr error
		for _, a := range target.authUsers {
			next, removed := meta.WithoutRole(a.role, role)
			if !removed {
				continue
			}
			res, err := rt.auth.db.ExecContext(ctx, q, next, a.id, a.role)
			if err != nil {
				updateErr = err
				break
			}
			n, err := res.RowsAffected()
			if err != nil {
				updateErr = err
				break
			}
			if n != 1 {
				updateErr = fmt.Errorf("user %s changed concurrently; run the command again", username)
				break
			}
			changed = true
		}
		release()
		if updateErr != nil {
			return updateErr
		}
	}

	next := target.role
	metaRole, metaErr := rt.Meta.UserRole(ctx, username)
	if metaErr != nil && !errors.Is(metaErr, meta.ErrNotFound) {
		return metaErr
	}
	if target.hasMeta && metaRole != "" {
		next, err = rt.Meta.RevokeUserRole(ctx, username, role)
		if err != nil {
			return err
		}
	} else if changed {
		// Persist the resulting role so both stores agree.
		next, _ = meta.WithoutRole(target.role, role)
		if err := rt.Meta.PutUser(ctx, username, username, next); err != nil {
			return err
		}
	}
	if !changed {
		out.Linef("User %s does not hold the %s role. Current roles: %s.", username, role, next)
		return nil
	}
	out.Successf("Revoked role %s from user %s. Current roles: %s.", role, username, next)
	if role == panel.RoleOps {
		remaining, err := rt.opsUsers(ctx)
		if err != nil {
			return err
		}
		if len(remaining) == 0 {
			out.Warnf("No users hold the ops role. Create a platform operator with %s:make-user --role ops.", c.cfg.appName())
		}
	}
	return nil
}
