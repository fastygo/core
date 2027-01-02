package appkit

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
	"go.laravel.com/console"
	_ "modernc.org/sqlite"
)

func opsTestConfig(t *testing.T) Config {
	t.Helper()
	dir := t.TempDir()
	for _, k := range []string{"ADMINITY_DSN", "ADMINITY_META_DSN", "ADMINITY_AUTH_DSN", "ADMINITY_TENANTS_CONFIG"} {
		t.Setenv(k, "")
	}
	dev, demo := false, false
	tenants := `{"label":"Organization","tenants":[{"id":"org-a","name":"A","column":true},{"id":"org-b","name":"B","column":true}],"memberships":{"owner":["org-a"],"root":["*"]}}`
	if err := os.WriteFile(filepath.Join(dir, "tenants.json"), []byte(tenants), 0o640); err != nil {
		t.Fatal(err)
	}
	return Config{AppName: "adminity", DataDir: dir, Dev: &dev, Demo: &demo}
}

func opsMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func opsAddUser(t *testing.T, rt *Runtime, username, role string) string {
	t.Helper()
	ctx := context.Background()
	u, err := rt.Users.UpsertUser(ctx, username+"@example.test", username, role, "Pass!12345")
	opsMust(t, err)
	opsMust(t, rt.Meta.PutUser(ctx, username, username+" Display", role))
	return u.ID
}

func opsOpen(t *testing.T) (*Runtime, Config) {
	t.Helper()
	cfg := opsTestConfig(t)
	ctx := context.Background()
	opsMust(t, Install(ctx, cfg, false))
	rt, err := Open(ctx, cfg)
	opsMust(t, err)
	t.Cleanup(func() { _ = rt.Close() })
	return rt, cfg
}

func runOpsCLI(cfg Config, kind string, args ...string) (string, error) {
	var out bytes.Buffer
	c := console.New(strings.NewReader(""), &out, &out)
	ctx := context.Background()
	if kind == "list" {
		err := (&opsListCmd{cfg: cfg}).Run(ctx, c)
		return out.String(), err
	}
	cmd := &revokeRoleCmd{cfg: cfg}
	fs := flag.NewFlagSet(cmd.Name(), flag.ContinueOnError)
	cmd.Flags(fs)
	if err := fs.Parse(args); err != nil {
		return out.String(), err
	}
	err := cmd.Run(ctx, c)
	return out.String(), err
}

type opsTestClient struct {
	t       *testing.T
	h       http.Handler
	cookies map[string]*http.Cookie
	csrf    string
}

func opsLogin(t *testing.T, h http.Handler, username string) *opsTestClient {
	t.Helper()
	c := &opsTestClient{t: t, h: h, cookies: map[string]*http.Cookie{}}
	w := c.send("POST", "/admin/api/auth/login", `{"username":"`+username+`","password":"Pass!12345"}`, "", "org-a")
	if w.Code != http.StatusOK {
		t.Fatalf("login %s: %d %s", username, w.Code, w.Body)
	}
	return c
}

type opsDeadlineRecorder struct {
	*httptest.ResponseRecorder
}

func (opsDeadlineRecorder) SetReadDeadline(time.Time) error  { return nil }
func (opsDeadlineRecorder) SetWriteDeadline(time.Time) error { return nil }

func (c *opsTestClient) send(method, path, body, token, tenant string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(panel.TenantHeader, tenant)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	} else {
		for _, ck := range c.cookies {
			req.AddCookie(ck)
		}
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(opsDeadlineRecorder{w}, req)
	if token == "" {
		for _, ck := range w.Result().Cookies() {
			c.cookies[ck.Name] = ck
		}
		var out map[string]any
		if json.Unmarshal(w.Body.Bytes(), &out) == nil {
			if csrf, ok := out["csrf"].(string); ok && csrf != "" {
				c.csrf = csrf
			}
		}
	}
	return w
}

func opsStatus(t *testing.T, label string, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("%s: status %d, want %d; body %s", label, w.Code, want, w.Body)
	}
}

func TestRevokingOpsImmediatelyDeniesExistingTokensAndSessions(t *testing.T) {
	for _, method := range []string{"cli", "rest"} {
		t.Run(method, func(t *testing.T) {
			cfg := opsTestConfig(t)
			ctx := context.Background()
			// owner reaches organizations only through the ops role; local remains
			// an organization admin of org-a after losing ops.
			opsMust(t, os.WriteFile(filepath.Join(cfg.DataDir, "tenants.json"), []byte("{\"label\":\"Organization\",\"tenants\":[{\"id\":\"org-a\",\"name\":\"A\",\"column\":true},{\"id\":\"org-b\",\"name\":\"B\",\"column\":true}],\"memberships\":{\"local\":[\"org-a\"],\"root\":[\"*\"]}}"), 0o640))
			opsMust(t, Install(ctx, cfg, false))
			rt, err := Open(ctx, cfg)
			opsMust(t, err)
			t.Cleanup(func() { _ = rt.Close() })
			ownerID := opsAddUser(t, rt, "owner", "ops,admin")
			localID := opsAddUser(t, rt, "local", "ops,admin")
			opsAddUser(t, rt, "root", "ops")
			h, err := rt.Handler()
			opsMust(t, err)

			local := opsLogin(t, h, "local")
			opsStatus(t, "local REST before revocation", local.send("GET", "/admin/api/plugins/health", "", "", "org-a"), 200)

			owner := opsLogin(t, h, "owner")
			opsStatus(t, "switch tenant", owner.send("POST", "/admin/api/tenant", "{\"id\":\"org-b\"}", "", "org-a"), 200)
			opsStatus(t, "confirm", owner.send("POST", "/admin/api/auth/confirm", "{\"password\":\"Pass!12345\"}", "", "org-b"), 200)
			created := owner.send("POST", "/admin/api/plugins/mcp/keys", "{\"name\":\"operator\",\"scopes\":[\"records.read\",\"modules.call\"]}", "", "org-b")
			opsStatus(t, "create token", created, 201)
			var key struct {
				Token string `json:"token"`
			}
			opsMust(t, json.Unmarshal(created.Body.Bytes(), &key))
			if key.Token == "" {
				t.Fatal("no token issued")
			}
			_, direct, err := rt.Tokens.CreateToken(ctx, "org-b", ownerID, "direct", []string{"records.read"}, time.Now().Add(time.Hour))
			opsMust(t, err)
			_, localToken, err := rt.Tokens.CreateToken(ctx, "org-a", localID, "local", []string{"records.read"}, time.Now().Add(time.Hour))
			opsMust(t, err)

			mcpBody := "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/call\",\"params\":{\"name\":\"datasets.list\",\"arguments\":{}}}"
			bearer := &opsTestClient{t: t, h: h, cookies: map[string]*http.Cookie{}}
			opsStatus(t, "REST before revocation", owner.send("GET", "/admin/api/plugins/health", "", "", "org-b"), 200)
			for _, tok := range []string{key.Token, direct.Raw} {
				opsStatus(t, "MCP before revocation", bearer.send("POST", "/mcp", mcpBody, tok, "org-b"), 200)
			}

			var root *opsTestClient
			if method == "rest" {
				root = opsLogin(t, h, "root")
				opsStatus(t, "root confirm", root.send("POST", "/admin/api/auth/confirm", "{\"password\":\"Pass!12345\"}", "", "org-a"), 200)
			}
			revoke := func(username string) {
				t.Helper()
				if method == "cli" {
					out, err := runOpsCLI(cfg, "revoke", "--username", username, "--role", "ops")
					if err != nil {
						t.Fatalf("revoke: %v %s", err, out)
					}
					return
				}
				b, _ := json.Marshal(map[string]any{"name": username + " Display", "roles": []string{"admin"}})
				req := httptest.NewRequest("PUT", "/admin/api/users/"+username, bytes.NewReader(b))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-CSRF-Token", root.csrf)
				req.Header.Set(panel.TenantHeader, "org-a")
				req.Header.Set("If-Match", meta.UserETag(username, username+" Display", "ops,admin"))
				for _, ck := range root.cookies {
					req.AddCookie(ck)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(opsDeadlineRecorder{w}, req)
				opsStatus(t, "REST revoke", w, 200)
			}

			revoke("owner")
			// The very next requests with the previously issued tokens are denied.
			opsStatus(t, "MCP after revocation", bearer.send("POST", "/mcp", mcpBody, key.Token, "org-b"), 403)
			opsStatus(t, "direct API token MCP after revocation", bearer.send("POST", "/mcp", mcpBody, direct.Raw, "org-b"), 403)
			opsStatus(t, "REST after revocation", owner.send("GET", "/admin/api/plugins/health", "", "", ""), 403)

			revoke("local")
			// REST platform routes authenticate browser sessions; the same existing
			// session loses platform access. API tokens never authenticate REST routes.
			rest := local.send("GET", "/admin/api/plugins/health", "", "", "org-a")
			opsStatus(t, "local REST after revocation", rest, 403)
			if !strings.Contains(rest.Body.String(), "Your role may not use this plugin.") {
				t.Fatalf("REST denial is not the platform permission check: %s", rest.Body)
			}
			opsStatus(t, "bearer cannot use REST platform route", bearer.send("GET", "/admin/api/plugins/health", "", key.Token, "org-a"), 401)

			// The local user keeps organization-admin access inside org-a.
			opsStatus(t, "org admin REST settings", local.send("GET", "/admin/api/settings", "", "", "org-a"), 200)
			opsStatus(t, "org admin MCP", bearer.send("POST", "/mcp", mcpBody, localToken.Raw, "org-a"), 200)
		})
	}
}

func TestMCPTokenRoleLookupFailureDoesNotUseFallback(t *testing.T) {
	rt, _ := opsOpen(t)
	ctx := context.Background()
	id := opsAddUser(t, rt, "owner", "ops,admin")
	opsMust(t, rt.Meta.PutUser(ctx, "owner", "Owner", "admin"))
	_, tok, err := rt.Tokens.CreateToken(ctx, "org-a", id, "token", []string{"records.read"}, time.Now().Add(time.Hour))
	opsMust(t, err)

	db, err := sql.Open("sqlite", filepath.Join(rt.DataDir, "panel.db"))
	opsMust(t, err)
	defer db.Close()
	_, err = db.Exec("ALTER TABLE users RENAME TO unavailable_users")
	opsMust(t, err)

	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok.Raw)
	w := httptest.NewRecorder()
	rt.Panel.MCPHandler().ServeHTTP(w, req)
	opsStatus(t, "MCP with unavailable role store", w, 403)
	if !strings.Contains(w.Body.String(), "Could not resolve the token owner's roles") {
		t.Fatalf("unexpected response: %s", w.Body)
	}
}

func TestRevokingOpsEndsImpersonation(t *testing.T) {
	rt, cfg := opsOpen(t)
	opsAddUser(t, rt, "owner", "ops,admin")
	opsAddUser(t, rt, "root", "ops")
	h, err := rt.Handler()
	opsMust(t, err)
	owner := opsLogin(t, h, "owner")
	opsStatus(t, "impersonate", owner.send("POST", "/admin/api/plugins/impersonate", `{"username":"root"}`, "", "org-a"), 200)
	opsStatus(t, "impersonated health", owner.send("GET", "/admin/api/plugins/health", "", "", "org-a"), 200)
	_, err = runOpsCLI(cfg, "revoke", "--username", "owner", "--role", "ops")
	opsMust(t, err)
	opsStatus(t, "health after impersonator lost ops", owner.send("GET", "/admin/api/plugins/health", "", "", "org-a"), 403)
}

func TestOpsListAndRevokeRoleCommands(t *testing.T) {
	rt, cfg := opsOpen(t)
	ctx := context.Background()
	opsAddUser(t, rt, "owner", "ops,admin")
	opsAddUser(t, rt, "root", "ops")
	opsAddUser(t, rt, "editor1", "editor")
	// An authentication account without a panel assignment uses its own role.
	_, err := rt.Users.UpsertUser(ctx, "legacy@example.test", "legacy", "ops", "Pass!12345")
	opsMust(t, err)
	// A panel demotion overrides the authentication store.
	opsAddUser(t, rt, "demoted", "ops,admin")
	opsMust(t, rt.Meta.PutUser(ctx, "demoted", "Demoted", "admin"))

	out, err := runOpsCLI(cfg, "list")
	opsMust(t, err)
	for _, want := range []string{"owner", "root", "legacy", "3 user(s) hold the ops role."} {
		if !strings.Contains(out, want) {
			t.Fatalf("list missing %q: %s", want, out)
		}
	}
	for _, unwanted := range []string{"editor1", "demoted"} {
		if strings.Contains(out, unwanted) {
			t.Fatalf("list unexpectedly contains %q: %s", unwanted, out)
		}
	}

	h, err := rt.Handler()
	opsMust(t, err)
	root := opsLogin(t, h, "root")
	health := root.send("GET", "/admin/api/plugins/health", "", "", "org-a")
	opsStatus(t, "health", health, 200)
	var healthBody map[string]any
	opsMust(t, json.Unmarshal(health.Body.Bytes(), &healthBody))
	if healthBody["ops_holders"] != float64(3) {
		t.Fatalf("health ops_holders = %v, want 3", healthBody["ops_holders"])
	}

	out, err = runOpsCLI(cfg, "revoke", "--username", "owner", "--role", "ops")
	opsMust(t, err)
	if !strings.Contains(out, "Revoked role ops") {
		t.Fatalf("unexpected output: %s", out)
	}
	role, err := rt.Meta.UserRole(ctx, "owner")
	opsMust(t, err)
	u, err := rt.Users.FindByEmail(ctx, "owner@example.test")
	opsMust(t, err)
	if role != "admin" || u.Role != "admin" {
		t.Fatalf("roles after revoke: panel %q, auth %q", role, u.Role)
	}
	users, err := rt.Meta.Users(ctx)
	opsMust(t, err)
	for _, m := range users {
		if m["username"] == "owner" && m["name"] != "owner Display" {
			t.Fatalf("display name changed: %q", m["name"])
		}
	}

	// Repeating the revocation is harmless.
	out, err = runOpsCLI(cfg, "revoke", "--username", "owner", "--role", "ops")
	opsMust(t, err)
	if !strings.Contains(out, "does not hold") {
		t.Fatalf("repeat revocation: %s", out)
	}

	_, err = runOpsCLI(cfg, "revoke", "--username", "legacy", "--role", "ops")
	opsMust(t, err)
	role, err = rt.Meta.UserRole(ctx, "legacy")
	opsMust(t, err)
	if role != "viewer" {
		t.Fatalf("legacy role = %q, want viewer", role)
	}

	orgAdmin := opsLogin(t, h, "owner")
	denied := orgAdmin.send("GET", "/admin/api/plugins/health", "", "", "org-a")
	opsStatus(t, "org admin health", denied, 403)
	if strings.Contains(denied.Body.String(), "ops_holders") {
		t.Fatal("org admin received ops_holders")
	}
	// The original password still works after revocation.
	opsLogin(t, h, "owner")

	for _, args := range [][]string{
		{"--role", "ops"},
		{"--username", "owner"},
		{"--username", "missing", "--role", "ops"},
		{"--username", "owner", "--role", "ops,admin"},
	} {
		if _, err := runOpsCLI(cfg, "revoke", args...); err == nil {
			t.Errorf("revoke %v succeeded, want error", args)
		}
	}

	// Restarting must not grant revoked roles back.
	opsMust(t, rt.Close())
	again, err := Open(ctx, cfg)
	opsMust(t, err)
	defer again.Close()
	role, err = again.Meta.UserRole(ctx, "owner")
	opsMust(t, err)
	if role != "admin" {
		t.Fatalf("role after restart = %q, want admin", role)
	}
}

func TestOpsCommandsApplyPendingUpgradeFirst(t *testing.T) {
	cfg := opsTestConfig(t)
	ctx := context.Background()
	rt, err := OpenStores(ctx, cfg)
	opsMust(t, err)
	opsMust(t, rt.Meta.PutRole(ctx, meta.Role{Name: "admin", Label: "Admin", Grants: map[string][]string{"*": {"*"}}}))
	opsAddUser(t, rt, "owner", "admin")
	opsAddUser(t, rt, "root", "admin")
	opsMust(t, rt.Close())

	out, err := runOpsCLI(cfg, "list")
	opsMust(t, err)
	if !strings.Contains(out, "2 user(s) hold the ops role.") {
		t.Fatalf("list after upgrade: %s", out)
	}
	_, err = runOpsCLI(cfg, "revoke", "--username", "owner", "--role", "ops")
	opsMust(t, err)
	rt, err = Open(ctx, cfg)
	opsMust(t, err)
	defer rt.Close()
	role, err := rt.Meta.UserRole(ctx, "owner")
	opsMust(t, err)
	if role != "admin" {
		t.Fatalf("owner role = %q, want admin", role)
	}
}

func TestMultipleOpsStartupWarning(t *testing.T) {
	rt, _ := opsOpen(t)
	ctx := context.Background()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	opsAddUser(t, rt, "root", "ops")
	rt.warnMultipleOps(ctx, logger)
	if logs.Len() != 0 {
		t.Fatalf("warning with one operator: %s", logs.String())
	}
	opsAddUser(t, rt, "owner", "ops,admin")
	rt.warnMultipleOps(ctx, logger)
	got := logs.String()
	if len(strings.Split(strings.TrimSpace(got), string([]byte{10})))-1 != 0 || !strings.Contains(got, "level=WARN") ||
		!strings.Contains(got, "2 users hold the ops") || !strings.Contains(got, "adminity:ops:list") {
		t.Fatalf("unexpected warning: %q", got)
	}
}

func TestOpsCommandsRegisteredOnCommandLine(t *testing.T) {
	cfg := opsTestConfig(t)
	ctx := context.Background()
	opsMust(t, Install(ctx, cfg, false))
	rt, err := Open(ctx, cfg)
	opsMust(t, err)
	opsAddUser(t, rt, "owner", "ops,admin")
	opsAddUser(t, rt, "root", "ops")
	opsMust(t, rt.Close())

	bin := filepath.Join(t.TempDir(), "lockapp")
	if out, err := exec.Command("go", "build", "-o", bin, "./internal/lockapp").CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	env := []string{}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "ADMINITY_") && !strings.HasPrefix(kv, "DATABASE_URL=") {
			env = append(env, kv)
		}
	}
	env = append(env, "ADMINITY_DATA="+cfg.DataDir, "ADMINITY_ENV=dev")
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v: %s", args, err, out)
		}
		return string(out)
	}
	if out := run("lockapp:ops:list"); !strings.Contains(out, "owner") || !strings.Contains(out, "root") {
		t.Fatalf("ops list: %s", out)
	}
	run("lockapp:user:revoke-role", "--username", "owner", "--role", "ops")
	if out := run("lockapp:ops:list"); strings.Contains(out, "owner@example.test") {
		t.Fatalf("revoked user still listed: %s", out)
	}
}
