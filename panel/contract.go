package panel

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/fastygo/core/schema"
)

// Contract is the machine-readable resources, actions, and API operations contract
// exposed by the panel for schema-first screen generators.
type Contract struct {
	Version   int               `json:"version"`
	Brand     string            `json:"brand"`
	Path      string            `json:"path"`
	Resources []schema.Resource `json:"resources"`
	Actions   []ContractAction  `json:"actions"`
	Routes    []ContractRoute   `json:"routes"`
	Plugins   []string          `json:"plugins,omitempty"`
}

// ContractAction describes a registered custom row or header action on a resource.
type ContractAction struct {
	Name       string               `json:"name"`
	Label      string               `json:"label"`
	Scope      string               `json:"scope"`
	Dataset    string               `json:"dataset,omitempty"`
	Collection string               `json:"collection,omitempty"`
	Grant      string               `json:"grant,omitempty"`
	Tone       string               `json:"tone,omitempty"`
	Confirm    string               `json:"confirm,omitempty"`
	Fields     []schema.ActionField `json:"fields,omitempty"`
	Endpoint   string               `json:"endpoint"`
}

// ContractRoute describes a registered panel or module HTTP API route.
type ContractRoute struct {
	Method      string `json:"method"`
	Path        string `json:"path"`
	OperationID string `json:"operationId"`
	Module      string `json:"module,omitempty"`
	// CookieTenantHeader is "required" or "exempt" for POST, PUT, PATCH and DELETE routes.
	CookieTenantHeader string `json:"cookieTenantHeader,omitempty"`
}

// Contract returns the machine-readable resources and actions contract for this panel.
func (p *Panel) Contract(ctx context.Context) (Contract, error) {
	enriched, err := p.resources(ctx)
	if err != nil {
		return Contract{}, err
	}
	sort.Slice(enriched, func(i, j int) bool {
		if enriched[i].Dataset != enriched[j].Dataset {
			return enriched[i].Dataset < enriched[j].Dataset
		}
		return enriched[i].Collection < enriched[j].Collection
	})

	p.mu.Lock()
	rawActions := append([]CustomAction(nil), p.actions...)
	p.mu.Unlock()

	actions := make([]ContractAction, 0, len(rawActions))
	for _, a := range rawActions {
		ds := a.Dataset
		if ds == "" {
			ds = "{dataset}"
		}
		col := a.Collection
		if col == "" {
			col = "{collection}"
		}
		endpoint := p.cfg.Path + "/api/resources/" + ds + "/" + col + "/actions/" + a.Name
		if a.Scope == "row" {
			endpoint = p.cfg.Path + "/api/resources/" + ds + "/" + col + "/records/{id}/actions/" + a.Name
		} else if a.Scope == "bulk" {
			endpoint = p.cfg.Path + "/api/resources/" + ds + "/" + col + "/bulk-actions/" + a.Name
		}
		actions = append(actions, ContractAction{
			Name:       a.Name,
			Label:      a.Label,
			Scope:      a.Scope,
			Dataset:    a.Dataset,
			Collection: a.Collection,
			Grant:      a.Grant,
			Tone:       a.Tone,
			Confirm:    a.Confirm,
			Fields:     append([]schema.ActionField(nil), a.Fields...),
			Endpoint:   endpoint,
		})
	}
	sort.Slice(actions, func(i, j int) bool {
		if actions[i].Dataset != actions[j].Dataset {
			return actions[i].Dataset < actions[j].Dataset
		}
		if actions[i].Collection != actions[j].Collection {
			return actions[i].Collection < actions[j].Collection
		}
		if actions[i].Scope != actions[j].Scope {
			return actions[i].Scope < actions[j].Scope
		}
		return actions[i].Name < actions[j].Name
	})

	rawRoutes := append([]apiRoute(nil), p.apiRoutes...)
	sort.Slice(rawRoutes, func(i, j int) bool {
		if rawRoutes[i].path != rawRoutes[j].path {
			return rawRoutes[i].path < rawRoutes[j].path
		}
		return rawRoutes[i].method < rawRoutes[j].method
	})
	rawRoutes = append(rawRoutes, apiRoute{method: "POST", path: MCPPath, auth: true, module: "mcp"})
	routes := make([]ContractRoute, 0, len(rawRoutes))
	for _, rt := range rawRoutes {
		if rt.path != MCPPath && !strings.Contains(rt.path, "/api/") {
			continue
		}
		cr := ContractRoute{
			Method:      rt.method,
			Path:        rt.path,
			OperationID: operationID(rt.method, rt.path, p.cfg.Path),
			Module:      rt.module,
		}
		if unsafeMethod(rt.method) {
			_, exempt := p.TenantHeaderExempt(rt.method, rt.path)
			if exempt {
				cr.CookieTenantHeader = "exempt"
			} else {
				cr.CookieTenantHeader = "required"
			}
		}
		routes = append(routes, cr)
	}

	var plugins []string
	for _, ext := range p.cfg.ExternalPlugins {
		if ext.Name != "" {
			plugins = append(plugins, ext.Name)
		}
	}
	sort.Strings(plugins)

	return Contract{
		Version:   1,
		Brand:     p.cfg.Brand,
		Path:      p.cfg.Path,
		Resources: enriched,
		Actions:   actions,
		Routes:    routes,
		Plugins:   plugins,
	}, nil
}

// ContractJSON marshals the panel contract as indented JSON.
func (p *Panel) ContractJSON(ctx context.Context) ([]byte, error) {
	c, err := p.Contract(ctx)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(c, "", "  ")
}

// visibleResources returns the resources the session's role may read. Both /api/meta and
// /api/contract use it.
func (p *Panel) visibleResources(ctx context.Context, s Session, rs []schema.Resource) []schema.Resource {
	visible := []schema.Resource{}
	for _, res := range rs {
		if p.Can(ctx, s.Role, res.Key(), "read") {
			visible = append(visible, res)
		}
	}
	return visible
}

func actionApplies(dataset, collection string, res schema.Resource) bool {
	return (dataset == "" || dataset == res.Dataset) && (collection == "" || collection == res.Collection)
}

// contractFor returns the contract restricted to the caller's role, grants and tenant.
func (p *Panel) contractFor(ctx context.Context, s Session) (Contract, error) {
	c, err := p.Contract(ctx)
	if err != nil {
		return Contract{}, err
	}
	p.mu.Lock()
	rawActions := append([]CustomAction(nil), p.actions...)
	p.mu.Unlock()

	visible := p.visibleResources(ctx, s, c.Resources)
	for i := range visible {
		res := visible[i]
		if len(res.Actions) == 0 {
			continue
		}
		kept := make([]schema.ResourceAction, 0, len(res.Actions))
		for _, ra := range res.Actions {
			allowed := false
			for _, a := range rawActions {
				if a.Name == ra.Name && a.Scope == ra.Scope && actionApplies(a.Dataset, a.Collection, res) {
					// The first matching registration is the one that executes.
					allowed = p.Can(ctx, s.Role, res.Key(), a.Grant)
					break
				}
			}
			if allowed {
				kept = append(kept, ra)
			}
		}
		if len(kept) == 0 {
			kept = nil
		}
		visible[i].Actions = kept
	}

	actions := make([]ContractAction, 0, len(c.Actions))
	for _, a := range c.Actions {
		for _, res := range visible {
			if !actionApplies(a.Dataset, a.Collection, res) {
				continue
			}
			effective, ok := p.findAction(res.Dataset, res.Collection, a.Name, a.Scope)
			if ok && p.Can(ctx, s.Role, res.Key(), a.Grant) && p.Can(ctx, s.Role, res.Key(), effective.Grant) {
				actions = append(actions, a)
				break
			}
		}
	}
	c.Resources = visible
	c.Actions = actions

	allowedPlugins := map[string]bool{}
	for _, pl := range p.pluginList(ctx, s) {
		allowedPlugins[pl.Name] = true
	}
	var plugins []string
	for _, name := range c.Plugins {
		if allowedPlugins[name] {
			plugins = append(plugins, name)
		}
	}
	c.Plugins = plugins

	routes := make([]ContractRoute, 0, len(c.Routes))
	for _, rt := range c.Routes {
		path := strings.TrimPrefix(rt.Path, p.cfg.Path)
		if _, platform := p.IsPlatformRoute(rt.Method, rt.Path); platform {
			if !IsOps(s.Role) {
				continue
			}
		}
		if path == "/api/roles" || strings.HasPrefix(path, "/api/users/") || path == "/api/settings" || strings.HasPrefix(path, "/api/auth-constructor") {
			if !IsOrgAdmin(s.Role) {
				continue
			}
		}
		if rest, ok := strings.CutPrefix(path, "/api/plugins/"); ok && !strings.HasPrefix(rest, "ext/") {
			name, _, _ := strings.Cut(rest, "/")
			if !allowedPlugins[name] {
				continue
			}
		}
		routes = append(routes, rt)
	}
	c.Routes = routes
	return c, nil
}

func (p *Panel) handleContract(w http.ResponseWriter, r *http.Request, s Session) {
	c, err := p.contractFor(r.Context(), s)
	var raw []byte
	if err == nil {
		raw, err = json.MarshalIndent(c, "", "  ")
	}
	if err != nil {
		p.logFailure(r.Context(), "build panel contract", err)
		internalErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}
