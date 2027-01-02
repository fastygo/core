package panel

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

// Built-in role names.
const (
	// RoleOps is the platform operator role with installation-wide access.
	RoleOps = "ops"
	// RoleAdmin is the organization owner role with full access inside their own organization(s).
	RoleAdmin = "admin"
)

// Operations a role can be granted on a resource.
var Operations = []string{"read", "create", "update", "delete", "restore", "forceDelete", "export", "pii"}

var roleName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,40}$`)

// IsOps reports whether roleStr includes the platform operator ("ops") role.
func IsOps(roleStr string) bool {
	return hasRole(roleStr, RoleOps)
}

// IsOrgAdmin reports whether roleStr includes either "ops" or organization owner ("admin").
func IsOrgAdmin(roleStr string) bool {
	return hasRole(roleStr, RoleOps) || hasRole(roleStr, RoleAdmin)
}

// SeedRoles creates the default roles and demo role assignments when none exist,
// and runs the idempotent ops-role upgrade migration on existing installations.
func (p *Panel) SeedRoles(ctx context.Context) error {
	if err := p.defaultRoles(ctx); err != nil {
		return err
	}
	if users, err := p.meta.Users(ctx); err == nil && len(users) == 0 {
		_ = p.meta.PutUser(ctx, "admin", "Admin", "ops,admin")
		_ = p.meta.PutUser(ctx, "editor", "Editor", "editor")
		_ = p.meta.PutUser(ctx, "viewer", "Viewer", "viewer")
	}
	return nil
}

func (p *Panel) defaultRoles(ctx context.Context) error {
	roles, err := p.meta.Roles(ctx)
	if err != nil {
		return err
	}
	if len(roles) > 0 {
		_, err := p.meta.MigrateOpsRole(ctx)
		return err
	}
	for _, r := range []meta.Role{
		{Name: RoleOps, Label: "Platform Operator", Grants: map[string][]string{"*": {"*"}}},
		{Name: RoleAdmin, Label: "Admin", Grants: map[string][]string{"*": {"*"}}},
		{Name: "editor", Label: "Editor", Grants: map[string][]string{"*": {"read", "create", "update", "delete", "restore", "export"}}},
		{Name: "viewer", Label: "Viewer", Grants: map[string][]string{"*": {"read", "export"}}},
	} {
		if err := p.meta.PutRole(ctx, r); err != nil {
			return err
		}
	}
	// Mark the upgrade migration applied on fresh installs so future org-scoped
	// admin users are never auto-promoted to ops.
	return p.meta.MarkMigration(ctx, meta.OpsRoleMigration)
}

func (p *Panel) role(ctx context.Context, name string) (meta.Role, bool) {
	roles, err := p.meta.Roles(ctx)
	if err != nil {
		return meta.Role{}, false
	}
	for _, r := range roles {
		if r.Name == name {
			return r, true
		}
	}
	return meta.Role{}, false
}

// RecordPolicy decides whether session s may perform op on a specific record.
type RecordPolicy func(ctx context.Context, s meta.Session, op string, rec Row) bool

type recordPolicyEntry struct {
	dataset    string
	collection string
	fn         RecordPolicy
	pred       RecordPredicate
}

// AddRecordPolicy registers a per-record permission policy for a resource.
func (p *Panel) AddRecordPolicy(dataset, collection string, fn RecordPolicy) {
	if fn == nil {
		return
	}
	p.mu.Lock()
	p.recordPolicies = append(p.recordPolicies, recordPolicyEntry{dataset: dataset, collection: collection, fn: fn})
	p.mu.Unlock()
}

func (p *Panel) hasRecordPolicies(dataset, collection string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, rp := range p.recordPolicies {
		if (rp.dataset == "" || rp.dataset == dataset) && (rp.collection == "" || rp.collection == collection) {
			return true
		}
	}
	return false
}

func (p *Panel) canRecord(ctx context.Context, s meta.Session, res schema.Resource, op string, rec Row) bool {
	if IsOrgAdmin(s.Role) {
		return true
	}
	p.mu.Lock()
	entries := append([]recordPolicyEntry(nil), p.recordPolicies...)
	p.mu.Unlock()
	for _, rp := range entries {
		if (rp.dataset == "" || rp.dataset == res.Dataset) && (rp.collection == "" || rp.collection == res.Collection) {
			if rp.pred != nil {
				if !rp.pred(ctx, s, op).Matches(rec) {
					return false
				}
			}
			if rp.fn != nil {
				if !rp.fn(ctx, s, op, rec) {
					return false
				}
			}
		}
	}
	return true
}

func hasRole(roleStr, target string) bool {
	for _, r := range meta.SplitRoles(roleStr) {
		if r == target {
			return true
		}
	}
	return false
}

// Can reports whether any assigned role (single or comma-separated) may perform op on resource key "dataset/collection".
func (p *Panel) Can(ctx context.Context, role, key, op string) bool {
	if IsOps(role) {
		return true
	}
	if name, ok := strings.CutPrefix(key, "plugin:"); ok {
		return p.canPlugin(ctx, role, name)
	}
	if hasRole(role, RoleAdmin) {
		return true
	}
	for _, rName := range meta.SplitRoles(role) {
		r, ok := p.role(ctx, rName)
		if !ok {
			continue
		}
		for _, k := range []string{key, "*"} {
			for _, g := range r.Grants[k] {
				if g == op || g == "*" {
					return true
				}
			}
		}
	}
	return false
}

// grantsFor returns the operations a role has on every resource, for the UI to hide what it may not do.
func (p *Panel) grantsFor(ctx context.Context, role string) map[string][]string {
	out := map[string][]string{}
	rs, _ := p.resources(ctx)
	for _, res := range rs {
		ops := []string{}
		for _, op := range Operations {
			if p.Can(ctx, role, res.Key(), op) {
				ops = append(ops, op)
			}
		}
		out[res.Key()] = ops
	}
	plugins := []string{}
	for _, pl := range p.plugins() {
		if p.canPlugin(ctx, role, pl.Name) {
			plugins = append(plugins, pl.Name)
		}
	}
	out["plugins"] = plugins
	if IsOps(role) {
		out["ops"] = []string{"platform", "roles", "users"}
		out["admin"] = []string{"roles", "users", "settings"}
	} else if hasRole(role, RoleAdmin) {
		out["admin"] = []string{"users", "settings"}
	}
	return out
}

func (p *Panel) canPlugin(ctx context.Context, role, name string) bool {
	if IsOps(role) {
		return true
	}
	for _, pl := range p.plugins() {
		if pl.Name != name {
			continue
		}
		if pl.SuperOnly {
			return false
		}
		if pl.AdminOnly {
			return hasRole(role, RoleAdmin)
		}
	}
	if hasRole(role, RoleAdmin) {
		return true
	}
	for _, rName := range meta.SplitRoles(role) {
		r, ok := p.role(ctx, rName)
		if !ok {
			continue
		}
		for _, k := range []string{"plugin:" + name, "*"} {
			for _, g := range r.Grants[k] {
				if g == "read" || g == "*" {
					return true
				}
			}
		}
	}
	return false
}

func (p *Panel) requireOps(w http.ResponseWriter, s meta.Session) bool {
	if !IsOps(s.Role) {
		writeErr(w, http.StatusForbidden, "forbidden", "Only platform operators may perform this action.")
		return false
	}
	return true
}

func (p *Panel) requireAdmin(w http.ResponseWriter, s meta.Session) bool {
	if !IsOrgAdmin(s.Role) {
		writeErr(w, http.StatusForbidden, "forbidden", "Only administrators may perform this action.")
		return false
	}
	return true
}

// userEmailMap builds a lowercase username -> email lookup from the auth user store when configured.
func (p *Panel) userEmailMap(ctx context.Context) map[string]string {
	out := map[string]string{}
	if p.cfg.Users == nil {
		return out
	}
	authUsers, err := p.cfg.Users.ListUsers(ctx)
	if err != nil {
		return out
	}
	for _, u := range authUsers {
		if u.Email == "" {
			continue
		}
		if u.Name != "" {
			out[strings.ToLower(strings.TrimSpace(u.Name))] = u.Email
		}
		out[strings.ToLower(strings.TrimSpace(u.Email))] = u.Email
	}
	return out
}

// userBelongsToTenant reports whether username belongs to tenantID under the configured Tenancy.
// When tenancy is disabled, all users belong to the single installation.
func (p *Panel) userBelongsToTenant(ctx context.Context, username, email, role, tenantID string) bool {
	if p.cfg.Tenancy == nil || p.cfg.Tenancy.Of == nil {
		return true
	}
	tenants := p.cfg.Tenancy.Of(ctx, meta.Session{
		Username: username,
		Email:    email,
		Role:     role,
	})
	return slices.ContainsFunc(tenants, func(t Tenant) bool { return t.ID == tenantID })
}

// visibleUsersFor returns the panel users visible to session s:
// ops sees all users across all organizations; org admin sees only non-ops users
// belonging to their active organization.
func (p *Panel) visibleUsersFor(ctx context.Context, s meta.Session) []map[string]string {
	rawUsers, _ := p.meta.Users(ctx)
	if IsOps(s.Role) {
		return rawUsers
	}
	tid := activeTenantID(ctx)
	emails := p.userEmailMap(ctx)
	out := make([]map[string]string, 0, len(rawUsers))
	for _, u := range rawUsers {
		if IsOps(u["role"]) {
			continue
		}
		uname := u["username"]
		email := emails[strings.ToLower(strings.TrimSpace(uname))]
		if !p.userBelongsToTenant(ctx, uname, email, u["role"], tid) {
			continue
		}
		out = append(out, u)
	}
	return out
}

func (p *Panel) registerAdminRoutes(base string) {
	p.api("GET "+base+"/api/roles", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.requireAdmin(w, s) {
			return
		}
		roles, err := p.meta.Roles(r.Context())
		if err != nil {
			coreErr(w, err)
			return
		}
		ops := IsOps(s.Role)
		rs, _ := p.resources(r.Context())
		keys := []string{}
		for _, res := range rs {
			keys = append(keys, res.Key())
		}
		sort.Strings(keys)
		rawUsers := p.visibleUsersFor(r.Context(), s)
		users := make([]map[string]any, 0, len(rawUsers))
		for _, u := range rawUsers {
			users = append(users, map[string]any{
				"username": u["username"],
				"name":     u["name"],
				"role":     u["role"],
				"roles":    meta.SplitRoles(u["role"]),
				"etag":     meta.UserETag(u["username"], u["name"], u["role"]),
			})
		}
		type roleView struct {
			meta.Role
			ETag string `json:"etag"`
		}
		views := make([]roleView, 0, len(roles))
		for _, role := range roles {
			if !ops && role.Name == RoleOps {
				continue
			}
			views = append(views, roleView{Role: role, ETag: meta.RoleETag(role)})
		}
		plugins := []string{}
		for _, pl := range p.plugins() {
			if !ops && pl.SuperOnly {
				continue
			}
			plugins = append(plugins, pl.Name)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"roles":          views,
			"resources":      keys,
			"operations":     Operations,
			"users":          users,
			"plugins":        plugins,
			"canManageRoles": ops,
		})
	})
	p.api("PUT "+base+"/api/roles/{name}", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.requireOps(w, s) {
			return
		}
		name := r.PathValue("name")
		if !roleName.MatchString(name) {
			writeErr(w, http.StatusUnprocessableEntity, "validation", "Role names use lowercase letters, digits, - and _.")
			return
		}
		var body meta.Role
		if err := decode(r, &body); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
			return
		}
		body.Name = name
		if body.Label == "" {
			body.Label = name
		}
		if name == RoleOps || name == RoleAdmin {
			body.Grants = map[string][]string{"*": {"*"}}
		}
		etag, err := p.meta.PutRoleChecked(r.Context(), body, ifMatch(r))
		if errors.Is(err, meta.ErrPrecondition) {
			writeErr(w, http.StatusConflict, "version_conflict", "This role was changed since the page was loaded. Reload and try again.")
			return
		}
		if err != nil {
			coreErr(w, err)
			return
		}
		w.Header().Set("ETag", "\""+etag+"\"")
		writeJSON(w, http.StatusOK, struct {
			meta.Role
			ETag string `json:"etag"`
		}{body, etag})
	})
	p.api("DELETE "+base+"/api/roles/{name}", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.requireOps(w, s) {
			return
		}
		name := r.PathValue("name")
		if name == RoleOps || name == RoleAdmin {
			writeErr(w, http.StatusUnprocessableEntity, "validation", "Built-in roles ops and admin cannot be deleted.")
			return
		}
		err := p.meta.DeleteRoleChecked(r.Context(), name, ifMatch(r))
		if errors.Is(err, meta.ErrPrecondition) {
			writeErr(w, http.StatusConflict, "version_conflict", "This role was changed since the page was loaded. Reload and try again.")
			return
		}
		if err != nil {
			coreErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	p.api("PUT "+base+"/api/users/{username}", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.requireAdmin(w, s) {
			return
		}
		var body struct {
			Name  string   `json:"name"`
			Role  string   `json:"role"`
			Roles []string `json:"roles"`
		}
		if err := decode(r, &body); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
			return
		}
		assigned := body.Roles
		if len(assigned) == 0 && body.Role != "" {
			assigned = meta.SplitRoles(body.Role)
		}
		joined := meta.JoinRoles(assigned)
		names := meta.SplitRoles(joined)
		if len(names) == 0 {
			writeErr(w, http.StatusUnprocessableEntity, "validation", "Select at least one role.")
			return
		}
		for _, rn := range names {
			if _, ok := p.role(r.Context(), rn); !ok {
				writeErr(w, http.StatusUnprocessableEntity, "validation", "Unknown role: "+rn)
				return
			}
		}
		username := r.PathValue("username")
		if !IsOps(s.Role) {
			if slices.Contains(names, RoleOps) {
				writeErr(w, http.StatusForbidden, "forbidden", "Only platform operators may assign the ops role.")
				return
			}
			curRole, rerr := p.meta.UserRole(r.Context(), username)
			if rerr == nil && IsOps(curRole) {
				writeErr(w, http.StatusForbidden, "forbidden", "Only platform operators may modify an ops user.")
				return
			}
			emails := p.userEmailMap(r.Context())
			email := emails[strings.ToLower(strings.TrimSpace(username))]
			if !p.userBelongsToTenant(r.Context(), username, email, curRole, activeTenantID(r.Context())) {
				writeErr(w, http.StatusForbidden, "forbidden", "You may only manage users in your active organization.")
				return
			}
		}
		ctx, unlock, err := p.meta.LockOperatorChanges(r.Context())
		if err != nil {
			coreErr(w, err)
			return
		}
		defer unlock()
		if roleListRemovesOps(names) {
			if err := p.checkOperatorChange(ctx, func(o *meta.OperatorState) {
				o.SetPanelUser(username, joined)
			}); err != nil {
				coreErr(w, err)
				return
			}
		}
		etag, err := p.meta.PutUserSyncedIfMatch(ctx, username, body.Name, joined, ifMatch(r))
		if errors.Is(err, meta.ErrPrecondition) {
			writeErr(w, http.StatusConflict, "version_conflict", "This user was changed since the page was loaded. Reload and try again.")
			return
		}
		if err != nil {
			coreErr(w, err)
			return
		}
		w.Header().Set("ETag", "\""+etag+"\"")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "role": joined, "roles": names, "etag": etag})
	})
}
