// Package appkit provides a reusable application factory for building
// multi-module, multi-tenant admin panels on top of fastygo/core without
// coupling to any specific domain module (such as CRM).
package appkit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/fastygo/server/pkg/ports"
	"github.com/fastygo/server/pkg/service"

	"github.com/fastygo/core/panel"
)

// Schema declares an Entity v3 dataset schema owned by a module.
type Schema struct {
	Dataset     string
	EntityModel json.RawMessage
	// ModuleID is the optional fastygo/server module name mounted on this dataset (e.g. "crm").
	ModuleID string
}

// Route declares a panel-relative HTTP API route owned by a module.
type Route struct {
	// Method is the HTTP verb (e.g. "GET", "POST", "PATCH", "DELETE").
	Method string
	// Path is the panel-relative API path (e.g. "/api/tickets/escalate").
	Path    string
	Handler func(w http.ResponseWriter, r *http.Request, s panel.Session)
}

// Permission declares a named permission owned by a module.
type Permission struct {
	Name        string
	Description string
	Roles       []string
}

// Action declares a named workflow/action identifier owned by a module for collision checks.
// For declarative panel row/header/bulk actions, also populate CustomActions.
type Action struct {
	Name        string
	Description string
}

// Migration is an idempotent schema or data migration run during install and startup.
type Migration struct {
	Name string
	Run  func(ctx context.Context, rt *Runtime) error
}

// Job is a background job started when the HTTP server starts and stopped on Runtime.Close.
type Job struct {
	Name  string
	Start func(ctx context.Context, rt *Runtime) (stop func(), err error)
}

// Module is a self-contained domain or UI feature module that plugs into an appkit application.
// Standalone auth widget modules can also plug in via ManifestPath, Routes, and Pages.
type Module struct {
	// Name uniquely identifies the module (required).
	Name string
	// ManifestPath is the optional repository-relative path to the module's UI manifest.json.
	ManifestPath string

	Schemas            []Schema
	Routes             []Route
	Permissions        []Permission
	Actions            []Action
	CustomActions      []panel.CustomAction
	Pages              []panel.CustomPage
	Dashboards         []panel.Dashboard
	FieldPolicies      []panel.FieldPolicy
	FieldPresentations []panel.FieldPresentation
	Settings           []panel.SettingDef
	Plugins            []panel.ExternalPlugin
	// TenantScoped declares column-tenancy policies contributed by this module.
	TenantScoped map[string]bool
	Migrations   []Migration
	Jobs         []Job

	// Optional lifecycle hooks for domain modules integrating deeply with fastygo/server.
	WrapStore      func(st ports.Store) ports.Store
	RegisterServer func(ctx context.Context, rt *Runtime, st ports.Store) error
	Mount          func(ctx context.Context, svc *service.CoreService) error
	// SeedDemo is called only when demo mode is explicitly opted into (--demo or ADMINITY_DEMO=1).
	SeedDemo      func(ctx context.Context, svc *service.CoreService) error
	RegisterPanel func(rt *Runtime) error
	ErasureHook   func(rt *Runtime) panel.ErasureHook
	RestoreHook   func(rt *Runtime) func(ctx context.Context) error
	DemoTenants   func() []panel.Tenant
}

func normalizeRouteKey(method, path string) string {
	m := strings.ToUpper(strings.TrimSpace(method))
	p := "/" + strings.Trim(strings.TrimSpace(path), "/")
	return m + " " + p
}

// ValidateModules rejects duplicate module names, routes, actions, permissions,
// pages, dashboards, datasets, migrations, and jobs with clear error messages.
func ValidateModules(mods []Module) error {
	modNames := make(map[string]bool, len(mods))
	routes := make(map[string]string)
	actions := make(map[string]string)
	perms := make(map[string]string)
	pages := make(map[string]string)
	dashboards := make(map[string]string)
	datasets := make(map[string]string)
	migrations := make(map[string]string)
	jobs := make(map[string]string)

	for i, m := range mods {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			return fmt.Errorf("module[%d]: name is required", i)
		}
		if modNames[name] {
			return fmt.Errorf("module collision: duplicate module name %q", name)
		}
		modNames[name] = true

		for _, s := range m.Schemas {
			ds := strings.TrimSpace(s.Dataset)
			if ds == "" {
				return fmt.Errorf("module %q: schema dataset is required", name)
			}
			if prev, ok := datasets[ds]; ok {
				return fmt.Errorf("dataset collision: %q declared by both module %q and module %q", ds, prev, name)
			}
			datasets[ds] = name
		}
		for _, r := range m.Routes {
			if strings.TrimSpace(r.Method) == "" || strings.TrimSpace(r.Path) == "" {
				return fmt.Errorf("module %q: route requires non-empty method and path", name)
			}
			key := normalizeRouteKey(r.Method, r.Path)
			if prev, ok := routes[key]; ok {
				return fmt.Errorf("route collision: %q declared by both module %q and module %q", key, prev, name)
			}
			routes[key] = name
		}
		for _, a := range m.Actions {
			an := strings.TrimSpace(a.Name)
			if an == "" {
				return fmt.Errorf("module %q: action name is required", name)
			}
			if prev, ok := actions[an]; ok {
				return fmt.Errorf("action collision: %q declared by both module %q and module %q", an, prev, name)
			}
			actions[an] = name
		}
		for _, ca := range m.CustomActions {
			an := strings.TrimSpace(ca.Name)
			if an == "" {
				return fmt.Errorf("module %q: custom action name is required", name)
			}
			key := strings.TrimSpace(ca.Dataset) + "/" + strings.TrimSpace(ca.Collection) + ":" + an
			if prev, ok := actions[key]; ok {
				return fmt.Errorf("action collision: %q declared by both module %q and module %q", key, prev, name)
			}
			actions[key] = name
		}
		for _, p := range m.Permissions {
			pn := strings.TrimSpace(p.Name)
			if pn == "" {
				return fmt.Errorf("module %q: permission name is required", name)
			}
			if prev, ok := perms[pn]; ok {
				return fmt.Errorf("permission collision: %q declared by both module %q and module %q", pn, prev, name)
			}
			perms[pn] = name
		}
		for _, pg := range m.Pages {
			slug := strings.TrimSpace(pg.Slug)
			if slug == "" {
				return fmt.Errorf("module %q: page slug is required", name)
			}
			if prev, ok := pages[slug]; ok {
				return fmt.Errorf("page collision: %q declared by both module %q and module %q", slug, prev, name)
			}
			pages[slug] = name
		}
		for _, d := range m.Dashboards {
			id := strings.TrimSpace(d.ID)
			if id == "" {
				return fmt.Errorf("module %q: dashboard id is required", name)
			}
			if prev, ok := dashboards[id]; ok {
				return fmt.Errorf("dashboard collision: %q declared by both module %q and module %q", id, prev, name)
			}
			dashboards[id] = name
		}
		for _, mig := range m.Migrations {
			mn := strings.TrimSpace(mig.Name)
			if mn == "" {
				return fmt.Errorf("module %q: migration name is required", name)
			}
			if prev, ok := migrations[mn]; ok {
				return fmt.Errorf("migration collision: %q declared by both module %q and module %q", mn, prev, name)
			}
			migrations[mn] = name
		}
		for _, j := range m.Jobs {
			jn := strings.TrimSpace(j.Name)
			if jn == "" {
				return fmt.Errorf("module %q: job name is required", name)
			}
			if prev, ok := jobs[jn]; ok {
				return fmt.Errorf("job collision: %q declared by both module %q and module %q", jn, prev, name)
			}
			jobs[jn] = name
		}
	}
	return nil
}

// ManifestPaths returns the ordered UI manifest paths declared by mods.
// One module list drives both the Go runtime and the UI screen composer.
func ManifestPaths(mods []Module) []string {
	out := make([]string, 0, len(mods))
	for _, m := range mods {
		if p := strings.TrimSpace(m.ManifestPath); p != "" {
			out = append(out, p)
		}
	}
	return out
}
