package appkit_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fastygo/core/appkit"
	"github.com/fastygo/core/panel"
)

func TestValidateModulesRejectsCollisions(t *testing.T) {
	noop := func(w http.ResponseWriter, r *http.Request, s panel.Session) {}
	cases := []struct {
		name string
		mods []appkit.Module
		want string
	}{
		{
			name: "duplicate module name",
			mods: []appkit.Module{{Name: "tickets"}, {Name: "tickets"}},
			want: "duplicate module name",
		},
		{
			name: "duplicate route",
			mods: []appkit.Module{
				{Name: "a", Routes: []appkit.Route{{Method: "POST", Path: "/api/items/run", Handler: noop}}},
				{Name: "b", Routes: []appkit.Route{{Method: "post", Path: "api/items/run/", Handler: noop}}},
			},
			want: "route collision",
		},
		{
			name: "duplicate action",
			mods: []appkit.Module{
				{Name: "a", Actions: []appkit.Action{{Name: "item.close"}}},
				{Name: "b", Actions: []appkit.Action{{Name: "item.close"}}},
			},
			want: "action collision",
		},
		{
			name: "duplicate dataset",
			mods: []appkit.Module{
				{Name: "a", Schemas: []appkit.Schema{{Dataset: "work", EntityModel: json.RawMessage("{}")}}},
				{Name: "b", Schemas: []appkit.Schema{{Dataset: "work", EntityModel: json.RawMessage("{}")}}},
			},
			want: "dataset collision",
		},
		{
			name: "duplicate page slug",
			mods: []appkit.Module{
				{Name: "a", Pages: []panel.CustomPage{{Slug: "overview", Title: "A"}}},
				{Name: "b", Pages: []panel.CustomPage{{Slug: "overview", Title: "B"}}},
			},
			want: "page collision",
		},
		{
			name: "duplicate dashboard id",
			mods: []appkit.Module{
				{Name: "a", Dashboards: []panel.Dashboard{{ID: "main", Title: "A"}}},
				{Name: "b", Dashboards: []panel.Dashboard{{ID: "main", Title: "B"}}},
			},
			want: "dashboard collision",
		},
		{
			name: "duplicate job name",
			mods: []appkit.Module{
				{Name: "a", Jobs: []appkit.Job{{Name: "sweep"}}},
				{Name: "b", Jobs: []appkit.Job{{Name: "sweep"}}},
			},
			want: "job collision",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := appkit.ValidateModules(tc.mods)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ValidateModules error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestEmptyStarterAppInstallsAndServesAuthRolesSettingsMediaBackups(t *testing.T) {
	ctx := context.Background()
	dev := false
	demo := false
	cfg := appkit.Config{
		AppName: "starter",
		Brand:   "Starter",
		DataDir: t.TempDir(),
		Dev:     &dev,
		Demo:    &demo,
		Modules: nil, // No business module
	}
	if err := appkit.Install(ctx, cfg, false); err != nil {
		t.Fatalf("install: %v", err)
	}
	rt, err := appkit.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer rt.Close()

	if _, err := rt.Users.UpsertUser(ctx, "admin@starter.test", "admin", "admin", "StarterPass!1"); err != nil {
		t.Fatalf("upsert user: %v", err)
	}
	if err := rt.Meta.PutUser(ctx, "admin", "Starter Admin", "admin"); err != nil {
		t.Fatalf("put user: %v", err)
	}

	h, err := rt.Handler()
	if err != nil {
		t.Fatalf("handler: %v", err)
	}

	// Sign in.
	loginReq := httptest.NewRequest(http.MethodPost, "/admin/api/auth/login", strings.NewReader(`{"username":"admin","password":"StarterPass!1"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.RemoteAddr = "127.0.0.1:12345"
	loginW := httptest.NewRecorder()
	h.ServeHTTP(loginW, loginReq)
	if loginW.Code != http.StatusOK {
		t.Fatalf("login: %d %s", loginW.Code, loginW.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, ck := range loginW.Result().Cookies() {
		if ck.Name == "laravel_session" {
			sessionCookie = ck
		}
	}
	if sessionCookie == nil {
		t.Fatal("missing session cookie")
	}

	for _, path := range []string{
		"/admin/api/auth/me",
		"/admin/api/roles",
		"/admin/api/settings",
		"/admin/api/uploads",
		"/admin/api/plugins/backups",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(sessionCookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: want 200, got %d %s", path, w.Code, w.Body.String())
		}
	}
}

func TestMultiModuleCompositionAndManifestPaths(t *testing.T) {
	ctx := context.Background()
	dev := true
	demo := false
	jobStarted := false
	jobStopped := false
	migRan := false

	mods := []appkit.Module{
		{
			Name:         "tickets",
			ManifestPath: "design/modules/tickets/manifest.json",
			Actions:      []appkit.Action{{Name: "tickets.close"}},
			Routes: []appkit.Route{{
				Method: "GET",
				Path:   "/api/tickets/ping",
				Handler: func(w http.ResponseWriter, r *http.Request, s panel.Session) {
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(`{"module":"tickets"}`))
				},
			}},
			Migrations: []appkit.Migration{{
				Name: "tickets.init",
				Run: func(_ context.Context, _ *appkit.Runtime) error {
					migRan = true
					return nil
				},
			}},
		},
		{
			Name:         "tasks",
			ManifestPath: "design/modules/tasks/manifest.json",
			Actions:      []appkit.Action{{Name: "tasks.complete"}},
			Jobs: []appkit.Job{{
				Name: "tasks.reminder",
				Start: func(_ context.Context, _ *appkit.Runtime) (func(), error) {
					jobStarted = true
					return func() { jobStopped = true }, nil
				},
			}},
		},
	}

	paths := appkit.ManifestPaths(mods)
	if len(paths) != 2 || paths[0] != "design/modules/tickets/manifest.json" || paths[1] != "design/modules/tasks/manifest.json" {
		t.Fatalf("ManifestPaths = %v", paths)
	}

	cfg := appkit.Config{
		AppName: "multi",
		DataDir: t.TempDir(),
		Dev:     &dev,
		Demo:    &demo,
		Modules: mods,
	}
	rt, err := appkit.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if !migRan {
		t.Fatal("expected module migration to run on Open")
	}
	if err := rt.StartJobs(ctx); err != nil {
		t.Fatalf("start jobs: %v", err)
	}
	if !jobStarted {
		t.Fatal("expected module job to start")
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if !jobStopped {
		t.Fatal("expected module job to stop on Close")
	}
}
