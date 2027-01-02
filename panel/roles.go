package panel

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"sort"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

// Operations a role can be granted on a resource.
var Operations = []string{"read", "create", "update", "delete", "restore", "forceDelete", "export", "pii"}

var roleName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,40}$`)

// defaultRoles seeds the three roles of the Tungsten demo: admin, editor, viewer.
// SeedRoles creates the default roles and demo role assignments when none exist.
func (p *Panel) SeedRoles(ctx context.Context) error {
	if err := p.defaultRoles(ctx); err != nil {
		return err
	}
	if users, err := p.meta.Users(ctx); err == nil && len(users) == 0 {
		_ = p.meta.PutUser(ctx, "admin", "Admin", "admin")
		_ = p.meta.PutUser(ctx, "editor", "Editor", "editor")
		_ = p.meta.PutUser(ctx, "viewer", "Viewer", "viewer")
	}
	return nil
}

func (p *Panel) defaultRoles(ctx context.Context) error {
	roles, err := p.meta.Roles(ctx)
	if err != nil || len(roles) > 0 {
		return err
	}
	for _, r := range []meta.Role{
		{Name: "admin", Label: "Admin", Grants: map[string][]string{"*": {"*"}}},
		{Name: "editor", Label: "Editor", Grants: map[string][]string{"*": {"read", "create", "update", "delete", "restore", "export"}}},
		{Name: "viewer", Label: "Viewer", Grants: map[string][]string{"*": {"read", "export"}}},
	} {
		if err := p.meta.PutRole(ctx, r); err != nil {
			return err
		}
	}
	return nil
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
	if hasRole(s.Role, "admin") {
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
	if hasRole(role, "admin") {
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
	if hasRole(role, "admin") {
		out["admin"] = []string{"roles", "users"}
	}
	return out
}

func (p *Panel) canPlugin(ctx context.Context, role, name string) bool {
	if hasRole(role, "admin") {
		return true
	}
	for _, pl := range p.plugins() {
		if pl.Name == name && pl.SuperOnly {
			return false
		}
	}
	for _, rName := range meta.SplitRoles(role) {
		r, ok := p.role(ctx, rName)
		if !ok {
			continue
		}
		for _, g := range r.Grants["plugin:"+name] {
			if g == "read" || g == "*" {
				return true
			}
		}
	}
	return false
}

func (p *Panel) requireAdmin(w http.ResponseWriter, s meta.Session) bool {
	if !hasRole(s.Role, "admin") {
		writeErr(w, http.StatusForbidden, "forbidden", "Only admins may manage roles.")
		return false
	}
	return true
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
		rs, _ := p.resources(r.Context())
		keys := []string{}
		for _, res := range rs {
			keys = append(keys, res.Key())
		}
		sort.Strings(keys)
		rawUsers, _ := p.meta.Users(r.Context())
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
			views = append(views, roleView{Role: role, ETag: meta.RoleETag(role)})
		}
		plugins := []string{}
		for _, pl := range p.plugins() {
			plugins = append(plugins, pl.Name)
		}
		writeJSON(w, http.StatusOK, map[string]any{"roles": views, "resources": keys, "operations": Operations, "users": users, "plugins": plugins})
	})
	p.api("PUT "+base+"/api/roles/{name}", func(w http.ResponseWriter, r *http.Request, s meta.Session) {
		if !p.requireAdmin(w, s) {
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
		if name == "admin" {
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
		if !p.requireAdmin(w, s) {
			return
		}
		if r.PathValue("name") == "admin" {
			writeErr(w, http.StatusUnprocessableEntity, "validation", "The admin role cannot be deleted.")
			return
		}
		err := p.meta.DeleteRoleChecked(r.Context(), r.PathValue("name"), ifMatch(r))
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
		etag, err := p.meta.PutUserIfMatch(r.Context(), username, body.Name, joined, ifMatch(r))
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
