package panel

import (
	"context"
	"net/http"
	"slices"

	fgauth "github.com/fastygo/auth"
	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

// Tenant is one workspace a user may work in.
type Tenant struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Datasets limits this tenant to specific fastygo/server datasets.
	// When empty, Config.Datasets (or all datasets) applies, which is used when
	// isolating rows inside shared datasets via Tenancy.Column.
	Datasets []string `json:"-"`
}

// Tenancy splits the panel between workspaces (teams, branches, shops).
// A signed-in user works in one tenant at a time, chosen from the sidebar switcher.
//
// Isolation works at dataset level (Tenant.Datasets combined with Config.Datasets),
// row level (Tenancy.Column on any resource whose schema includes that field), and
// metadata level (trash, activity, views, uploads, notifications, logs, backups).
type Tenancy struct {
	// Column is an optional Entity v3 field name (such as "team_id" or "tenantId")
	// used to narrow records inside shared datasets.
	Column string
	// TenantScoped overrides the column-tenancy policy per collection. Keys are a collection name
	// ("contacts") or "dataset/collection"; the dataset-specific key wins.
	// Under column tenancy every collection is tenant-scoped unless its value is false (shared).
	// These flags live only in panel configuration and do not change Entity v3 schemas.
	TenantScoped map[string]bool `json:"tenantScoped,omitempty"`
	// Of returns the tenants the signed-in session may access.
	// A user with no tenants is denied access to the panel.
	Of func(ctx context.Context, s meta.Session) []Tenant
	// All returns every configured tenant for background jobs (such as scheduled
	// backups and retention pruning) that run without an interactive user session.
	All func(ctx context.Context) []Tenant
	// Label is shown above the tenant switcher (e.g. "Team", "Shop").
	// Empty defaults to the localized "Workspace" label in the UI.
	Label string
}

// collectionTenantScoped reports whether column tenancy scopes collection. The default is true;
// only an explicit false flag marks a collection as shared.
func (t *Tenancy) collectionTenantScoped(dataset, collection string) bool {
	if t == nil || t.TenantScoped == nil {
		return true
	}
	if v, ok := t.TenantScoped[dataset+"/"+collection]; ok {
		return v
	}
	if v, ok := t.TenantScoped[collection]; ok {
		return v
	}
	return true
}

type tenantKey struct{}
type askedTenantKey struct{}

type tenantScope struct {
	column  string
	label   string
	current Tenant
	all     []Tenant
}

// CurrentTenant returns the active tenant for a panel request.
// ok is false outside a panel request or when Config.Tenancy is nil.
func CurrentTenant(ctx context.Context) (Tenant, bool) {
	s, ok := ctx.Value(tenantKey{}).(*tenantScope)
	if !ok || s == nil {
		return Tenant{}, false
	}
	return s.current, true
}

// InTenant pins a request to a specific tenant ID (for programmatic/API clients).
// Tenancy.Of still checks membership: if the user does not belong to that tenant,
// the request is refused with 403 rather than falling back to another tenant.
func InTenant(r *http.Request, id string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), askedTenantKey{}, id))
}

// WithTenantID attaches a tenant ID to a background context (e.g. for Notify or CreateBackup).
func WithTenantID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, tenantKey{}, &tenantScope{current: Tenant{ID: id}})
}

// WithTenant attaches a full tenant scope (including dataset limits and column isolation)
// to a background context so scheduled backups and retention run with the same isolation as HTTP requests.
func (p *Panel) WithTenant(ctx context.Context, t Tenant) context.Context {
	sc := &tenantScope{current: t}
	if p.cfg.Tenancy != nil {
		sc.column = p.cfg.Tenancy.Column
		sc.label = p.cfg.Tenancy.Label
	}
	return context.WithValue(ctx, tenantKey{}, sc)
}

// AllTenants returns all configured tenants for background jobs.
// Returns nil when tenancy is not enabled (single-tenant default mode).
func (p *Panel) AllTenants(ctx context.Context) []Tenant {
	if p.cfg.Tenancy == nil {
		return nil
	}
	var raw []Tenant
	if p.cfg.Tenancy.All != nil {
		raw = p.cfg.Tenancy.All(ctx)
	} else if p.cfg.Tenancy.Of != nil {
		raw = p.cfg.Tenancy.Of(ctx, meta.Session{Role: "admin"})
	}
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(raw))
	out := make([]Tenant, 0, len(raw))
	for _, t := range raw {
		if t.ID == "" || seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		out = append(out, t)
	}
	return out
}

func tenantOf(ctx context.Context) *tenantScope {
	s, _ := ctx.Value(tenantKey{}).(*tenantScope)
	return s
}

func activeTenantID(ctx context.Context) string {
	if s := tenantOf(ctx); s != nil && s.current.ID != "" {
		return s.current.ID
	}
	return meta.DefaultTenant
}

func (p *Panel) resolveTenant(r *http.Request, s meta.Session) (context.Context, int, string, string) {
	if p.cfg.Tenancy == nil || p.cfg.Tenancy.Of == nil {
		return r.Context(), 0, "", ""
	}
	all := p.cfg.Tenancy.Of(r.Context(), s)
	if len(all) == 0 {
		return r.Context(), http.StatusForbidden, "no_tenant", "You belong to no workspace."
	}
	find := func(id string) int {
		return slices.IndexFunc(all, func(t Tenant) bool { return t.ID == id })
	}
	current := all[0]
	if asked, ok := r.Context().Value(askedTenantKey{}).(string); ok && asked != "" {
		i := find(asked)
		if i < 0 {
			return r.Context(), http.StatusForbidden, "forbidden_tenant", "You do not belong to this workspace."
		}
		current = all[i]
	} else if s.TenantID != "" {
		if i := find(s.TenantID); i >= 0 {
			current = all[i]
		}
	}
	sc := &tenantScope{
		column:  p.cfg.Tenancy.Column,
		label:   p.cfg.Tenancy.Label,
		current: current,
		all:     all,
	}
	return context.WithValue(r.Context(), tenantKey{}, sc), 0, "", ""
}

func (p *Panel) tenancyPayload(ctx context.Context) map[string]any {
	s := tenantOf(ctx)
	if s == nil || len(s.all) == 0 {
		return nil
	}
	return map[string]any{
		"label":   s.label,
		"current": s.current,
		"tenants": s.all,
	}
}

func (p *Panel) handleSwitchTenant(w http.ResponseWriter, r *http.Request, s meta.Session) {
	sc := tenantOf(r.Context())
	if sc == nil || p.cfg.Tenancy == nil {
		writeErr(w, http.StatusNotFound, "not_found", "Tenancy is not enabled.")
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	form := isTenantForm(r)
	var decodeErr error
	if form {
		// The CSRF check parses the form only when the token is not in a header.
		r.Body = http.MaxBytesReader(w, r.Body, p.maxRequestBytes())
		decodeErr = r.ParseForm()
		body.ID = r.PostForm.Get("id")
	} else {
		decodeErr = decode(r, &body)
	}
	if decodeErr != nil || body.ID == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "Tenant id is required.")
		return
	}
	i := slices.IndexFunc(sc.all, func(t Tenant) bool { return t.ID == body.ID })
	if i < 0 {
		writeErr(w, http.StatusForbidden, "forbidden_tenant", "You do not belong to this workspace.")
		return
	}
	s.TenantID = sc.all[i].ID
	if sess := fgauth.Session(r.Context()); sess != nil {
		sess.Put("panel.tenant", s.TenantID)
	}
	if form {
		http.Redirect(w, r, p.cfg.Path+"/", http.StatusSeeOther)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tenant":   sc.all[i],
		"redirect": p.cfg.Path,
	})
}

// datasetAllowed reports whether dataset is visible under Config.Datasets and the active tenant.
func (p *Panel) datasetAllowed(ctx context.Context, dataset string) bool {
	if dataset == p.mediaDataset() {
		return false // media metadata is served by the uploads API, not as a resource
	}
	if len(p.cfg.Datasets) > 0 && !contains(p.cfg.Datasets, dataset) {
		return false
	}
	if s := tenantOf(ctx); s != nil && len(s.current.Datasets) > 0 {
		return contains(s.current.Datasets, dataset)
	}
	return true
}

// applyTenantField hides the tenant column from UI fields while recording it in res.TenantField.
func applyTenantField(ctx context.Context, res schema.Resource) schema.Resource {
	s := tenantOf(ctx)
	if s == nil || s.column == "" {
		return res
	}
	if _, ok := res.Field(s.column); !ok {
		return res
	}
	res.TenantField = s.column
	filtered := make([]schema.Field, 0, len(res.Fields)-1)
	for _, f := range res.Fields {
		if f.Name == s.column {
			continue
		}
		filtered = append(filtered, f)
	}
	res.Fields = filtered
	if res.TitleField == s.column {
		res.TitleField = ""
		for _, f := range res.Fields {
			if f.Type == "string" {
				res.TitleField = f.Name
				break
			}
		}
	}
	if res.TabField == s.column {
		res.TabField = ""
	}
	return res
}

// recordInTenant reports whether a core record belongs to the active tenant when column isolation is active.
func recordInTenant(ctx context.Context, res schema.Resource, data map[string]any) bool {
	if res.TenantField == "" {
		return true
	}
	s := tenantOf(ctx)
	if s == nil {
		return true
	}
	return str(data[res.TenantField]) == s.current.ID
}

// stampTenant sets the tenant column on a record payload being created/imported.
func stampTenant(ctx context.Context, res schema.Resource, data map[string]any) {
	if res.TenantField == "" {
		return
	}
	if s := tenantOf(ctx); s != nil {
		data[res.TenantField] = s.current.ID
	}
}
