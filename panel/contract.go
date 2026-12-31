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
	routes := make([]ContractRoute, 0, len(rawRoutes))
	for _, rt := range rawRoutes {
		if !strings.Contains(rt.path, "/api/") {
			continue
		}
		routes = append(routes, ContractRoute{
			Method:      rt.method,
			Path:        rt.path,
			OperationID: operationID(rt.method, rt.path, p.cfg.Path),
			Module:      rt.module,
		})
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

func (p *Panel) handleContract(w http.ResponseWriter, r *http.Request, _ Session) {
	raw, err := p.ContractJSON(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}
