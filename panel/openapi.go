package panel

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/fastygo/core/meta"
)

// OpenAPI 3.1 document for the panel API, generated from the routes registered by the panel
// and by modules through HandleAPI. It is served at <panel path>/api/openapi.json.

type apiRoute struct {
	method string
	path   string // pattern path without the method, including the panel base path
	auth   bool
	module string
}

func (p *Panel) recordRoute(pattern string, auth bool, module string) {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		method, path = http.MethodGet, pattern
	}
	p.apiRoutes = append(p.apiRoutes, apiRoute{method: method, path: path, auth: auth, module: module})
}

// HandleAPI registers a module route under the panel path with the same session, CSRF, role and
// tenant checks as the built-in API. pattern is like "POST /api/modules/example/{id}".
// module names the module in the generated OpenAPI document.
func (p *Panel) HandleAPI(module, pattern string, h func(w http.ResponseWriter, r *http.Request, s Session)) {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		method, path = http.MethodGet, pattern
	}
	full := method + " " + p.cfg.Path + path
	p.recordRoute(full, true, module)
	p.api(full, h)
}

// Session is the signed-in panel session, passed to module route handlers.
type Session = meta.Session

// OpenAPI returns the generated OpenAPI 3.1 document.
func (p *Panel) OpenAPI() []byte {
	routes := append([]apiRoute(nil), p.apiRoutes...)
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].path != routes[j].path {
			return routes[i].path < routes[j].path
		}
		return routes[i].method < routes[j].method
	})
	// POST /mcp is mounted outside the panel path but is a cookie-session write too.
	routes = append(routes, apiRoute{method: http.MethodPost, path: MCPPath, auth: true, module: "mcp"})
	paths := map[string]map[string]any{}
	for _, rt := range routes {
		if rt.path != MCPPath && (!strings.Contains(rt.path, "/api/") || strings.HasSuffix(rt.path, "/api/openapi.json")) {
			continue
		}
		item := paths[rt.path]
		if item == nil {
			item = map[string]any{}
			paths[rt.path] = item
		}
		op := map[string]any{
			"operationId": operationID(rt.method, rt.path, p.cfg.Path),
			"summary":     routeSummary(rt),
			"responses": map[string]any{
				"200":     map[string]any{"description": "Success", "content": map[string]any{"application/json": map[string]any{"schema": metadataResponseSchema(rt.path)}}},
				"default": map[string]any{"description": "Error", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Error"}}}},
			},
		}
		var params []map[string]any
		for _, seg := range strings.Split(rt.path, "/") {
			if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
				name := strings.TrimSuffix(strings.TrimPrefix(seg, "{"), "}")
				if name == "path" {
					continue
				}
				params = append(params, map[string]any{"name": name, "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
			}
		}
		if len(params) > 0 {
			op["parameters"] = params
		}
		if rt.auth {
			op["security"] = []map[string]any{{"sessionCookie": []string{}}}
			if rt.method != http.MethodGet && rt.method != http.MethodHead {
				op["parameters"] = append(params, map[string]any{"name": "X-CSRF-Token", "in": "header", "required": true, "schema": map[string]any{"type": "string"}})
			}
		} else {
			op["security"] = []map[string]any{}
		}
		if unsafeMethod(rt.method) {
			// Cookie-session writes must send X-Adminity-Tenant unless the route is exempt.
			// A bearer token on /mcp carries its own tenant and needs no header.
			_, exempt := p.TenantHeaderExempt(rt.method, rt.path)
			if exempt {
				op["x-cookie-tenant-header"] = "exempt"
			} else {
				op["x-cookie-tenant-header"] = "required"
			}
			if rt.path == MCPPath {
				op["x-bearer-tenant-header"] = "not-required"
			}
		}
		if rt.module != "" {
			op["tags"] = []string{"module:" + rt.module}
			op["x-module"] = rt.module
		} else {
			op["tags"] = []string{"panel"}
		}
		item[strings.ToLower(rt.method)] = op
	}
	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "Admin panel API",
			"version":     p.cfg.Version,
			"description": "Generated from the registered panel and module routes. Do not edit by hand.",
		},
		"servers": []map[string]any{{"url": "/"}},
		"paths":   paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"sessionCookie": map[string]any{"type": "apiKey", "in": "cookie", "name": p.sessionCookieName()},
			},
			"schemas": map[string]any{
				"Field":    fieldSchema(),
				"Resource": resourceSchema(),
				"Error": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"error": map[string]any{"type": "object", "properties": map[string]any{
							"code": map[string]any{"type": "string"}, "message": map[string]any{"type": "string"},
						}},
					},
				},
			},
		},
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	_ = enc.Encode(doc)
	return buf.Bytes()
}

func operationID(method, path, base string) string {
	s := strings.TrimPrefix(path, base)
	s = strings.NewReplacer("/", "_", "{", "", "}", "", ".", "_", "-", "_").Replace(s)
	return strings.ToLower(method) + s
}

func routeSummary(rt apiRoute) string {
	if rt.module != "" {
		return rt.module + " module route"
	}
	return "Panel API route"
}

func (p *Panel) handleOpenAPI(w http.ResponseWriter, r *http.Request, s Session) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(p.OpenAPI())
}

func (p *Panel) routeRecorded(pattern string) bool {
	for _, rt := range p.apiRoutes {
		if rt.method+" "+rt.path == pattern {
			return true
		}
	}
	return false
}

func fieldSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name": map[string]any{"type": "string"}, "label": map[string]any{"type": "string"},
			"type": map[string]any{"type": "string"}, "control": map[string]any{"type": "string"},
			"column": map[string]any{"type": "string"}, "options": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"filterable":    map[string]any{"type": "boolean", "description": "FieldPresentation: the field is offered as a list filter."},
			"filterOrder":   map[string]any{"type": "integer", "description": "FieldPresentation: position of the filter."},
			"filterChoices": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Values offered by the field's list filter."},
			"format":        map[string]any{"type": "string", "enum": []string{"date", "datetime", "money"}, "description": "Formatting hint."},
			"currencyField": map[string]any{"type": "string", "description": "Sibling field holding the ISO 4217 currency of a money field."},
		},
	}
}

func resourceSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"dataset": map[string]any{"type": "string"}, "collection": map[string]any{"type": "string"},
			"label": map[string]any{"type": "string"}, "tabField": map[string]any{"type": "string"},
			"fields": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Field"}},
		},
	}
}

// metadataResponseSchema documents resource metadata returned by /api/meta and record lists.
func metadataResponseSchema(path string) map[string]any {
	switch {
	case strings.HasSuffix(path, "/api/meta"):
		return map[string]any{"type": "object", "properties": map[string]any{
			"resources": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Resource"}},
		}}
	case strings.HasSuffix(path, "/records") && strings.Contains(path, "/resources/"):
		return map[string]any{"type": "object", "properties": map[string]any{
			"resource": map[string]any{"$ref": "#/components/schemas/Resource"},
			"records":  map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
			"total":    map[string]any{"type": "integer"},
		}}
	}
	return map[string]any{}
}
