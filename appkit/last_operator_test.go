package appkit

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
	"go.laravel.com/console"
)

const confirmBody = "{\"password\":\"Pass!12345\"}"

func putOpsUser(t *testing.T, rt *Runtime, c *opsTestClient, username string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	opsMust(t, err)
	req := httptest.NewRequest("PUT", "/admin/api/users/"+username, bytes.NewReader(b))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", c.csrf)
	req.Header.Set(panel.TenantHeader, "org-a")
	users, err := rt.Meta.Users(context.Background())
	opsMust(t, err)
	for _, u := range users {
		if u["username"] == username {
			req.Header.Set("If-Match", meta.UserETag(username, u["name"], u["role"]))
		}
	}
	for _, ck := range c.cookies {
		req.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(opsDeadlineRecorder{w}, req)
	return w
}

func lastOperatorCount(t *testing.T, rt *Runtime, want int) {
	t.Helper()
	users, err := rt.opsUsers(context.Background())
	opsMust(t, err)
	if len(users) != want {
		t.Fatalf("platform operators = %d, want %d", len(users), want)
	}
}

func opsConflict(t *testing.T, label string, w *httptest.ResponseRecorder) {
	t.Helper()
	opsStatus(t, label, w, http.StatusConflict)
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	opsMust(t, json.Unmarshal(w.Body.Bytes(), &body))
	if body.Error.Code != "last_operator" {
		t.Fatalf("%s: unexpected body %s", label, w.Body)
	}
}

func TestRevokeRoleProtectsLastOperator(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		name := "panel"
		if fallback {
			name = "authentication fallback"
		}
		t.Run(name, func(t *testing.T) {
			rt, cfg := opsOpen(t)
			ctx := context.Background()
			if fallback {
				opsMust(t, rt.Meta.DeleteUser(ctx, "root"))
				_, err := rt.Users.UpsertUser(ctx, "root@example.test", "root", "ops,admin", "Pass!12345")
				opsMust(t, err)
			} else {
				opsAddUser(t, rt, "root", "ops,admin")
			}
			// A panel-only assignment is not an account that can operate the installation.
			opsMust(t, rt.Meta.PutUser(ctx, "ghost", "Ghost", "ops"))

			for _, extra := range [][]string{nil, {"--force=false"}} {
				args := append([]string{"--username", "root", "--role", "ops"}, extra...)
				out, err := runOpsCLI(cfg, "revoke", args...)
				if err == nil || !strings.Contains(err.Error(), "last platform operator") || !strings.Contains(err.Error(), "--force") {
					t.Fatalf("revoke %v: err=%v output=%s", args, err, out)
				}
				lastOperatorCount(t, rt, 1)
				auth, err := rt.Users.FindByEmail(ctx, "root@example.test")
				opsMust(t, err)
				if auth.Role != "ops,admin" {
					t.Fatalf("refused revocation changed authentication role to %q", auth.Role)
				}
			}

			_, err := runOpsCLI(cfg, "revoke", "--username", "ghost", "--role", "ops")
			opsMust(t, err)
			_, err = runOpsCLI(cfg, "revoke", "--username", "root", "--role", "admin")
			opsMust(t, err)
			lastOperatorCount(t, rt, 1)

			opsAddUser(t, rt, "second", "ops")
			_, err = runOpsCLI(cfg, "revoke", "--username", "second", "--role", "ops")
			opsMust(t, err)
			lastOperatorCount(t, rt, 1)

			out, err := runOpsCLI(cfg, "revoke", "--username", "root", "--role", "ops", "--force")
			opsMust(t, err)
			lastOperatorCount(t, rt, 0)
			if !strings.Contains(out, "No users hold the ops role") {
				t.Fatalf("forced revocation did not warn: %s", out)
			}
		})
	}
}

func TestUserAPIProtectsLastOperator(t *testing.T) {
	rt, _ := opsOpen(t)
	ctx := context.Background()
	opsAddUser(t, rt, "root", "ops,admin")
	h, err := rt.Handler()
	opsMust(t, err)
	root := opsLogin(t, h, "root")
	opsStatus(t, "confirm", root.send("POST", "/admin/api/auth/confirm", confirmBody, "", "org-a"), 200)

	opsConflict(t, "roles", putOpsUser(t, rt, root, "root", map[string]any{"name": "Changed", "roles": []string{"admin"}}))
	opsConflict(t, "role", putOpsUser(t, rt, root, "root", map[string]any{"name": "Changed", "role": "viewer"}))
	forced := putOpsUser(t, rt, root, "root", map[string]any{"name": "Changed", "roles": []string{"admin"}, "force": true})
	if forced.Code < 400 {
		t.Fatalf("API force removed the last operator: %d %s", forced.Code, forced.Body)
	}
	lastOperatorCount(t, rt, 1)
	role, err := rt.Meta.UserRole(ctx, "root")
	opsMust(t, err)
	if role != "ops,admin" {
		t.Fatalf("role after refused updates = %q", role)
	}

	opsStatus(t, "rename last operator", putOpsUser(t, rt, root, "root", map[string]any{"name": "Root", "roles": []string{"ops", "admin"}}), 200)
	opsStatus(t, "grant second operator", putOpsUser(t, rt, root, "second", map[string]any{"name": "Second", "roles": []string{"ops"}}), 200)

	// An account whose ops role exists only in the authentication store is protected too.
	opsMust(t, rt.Meta.DeleteUser(ctx, "root"))
	opsConflict(t, "authentication fallback", putOpsUser(t, rt, root, "root", map[string]any{"name": "Root", "roles": []string{"admin"}}))

	opsAddUser(t, rt, "second", "ops")
	opsStatus(t, "demote with another operator", putOpsUser(t, rt, root, "second", map[string]any{"name": "Second", "roles": []string{"editor"}}), 200)
	opsStatus(t, "grant again", putOpsUser(t, rt, root, "second", map[string]any{"name": "Second", "roles": []string{"ops"}}), 200)
	opsStatus(t, "demote root", putOpsUser(t, rt, root, "root", map[string]any{"name": "Root", "roles": []string{"admin"}}), 200)
	lastOperatorCount(t, rt, 1)
}

func TestConcurrentOperatorRevocationsKeepOne(t *testing.T) {
	rt, cfg := opsOpen(t)
	opsAddUser(t, rt, "root", "ops")
	opsAddUser(t, rt, "second", "ops")
	h, err := rt.Handler()
	opsMust(t, err)
	second := opsLogin(t, h, "second")
	opsStatus(t, "confirm", second.send("POST", "/admin/api/auth/confirm", confirmBody, "", "org-a"), 200)

	b, err := json.Marshal(map[string]any{"name": "root Display", "roles": []string{"viewer"}})
	opsMust(t, err)
	req := httptest.NewRequest("PUT", "/admin/api/users/root", bytes.NewReader(b))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", second.csrf)
	req.Header.Set(panel.TenantHeader, "org-a")
	req.Header.Set("If-Match", meta.UserETag("root", "root Display", "ops"))
	for _, ck := range second.cookies {
		req.AddCookie(ck)
	}

	start := make(chan struct{})
	var cliErr error
	api := httptest.NewRecorder()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, cliErr = runOpsCLI(cfg, "revoke", "--username", "second", "--role", "ops")
	}()
	go func() {
		defer wg.Done()
		<-start
		h.ServeHTTP(opsDeadlineRecorder{api}, req)
	}()
	close(start)
	wg.Wait()

	lastOperatorCount(t, rt, 1)
	if cliErr == nil {
		if api.Code != http.StatusConflict && api.Code != http.StatusForbidden {
			t.Fatalf("CLI succeeded and API returned %d %s", api.Code, api.Body)
		}
	} else {
		if !strings.Contains(cliErr.Error(), "last platform operator") {
			t.Fatalf("CLI error: %v", cliErr)
		}
		opsStatus(t, "API concurrent revoke", api, 200)
	}
}

func TestMakeUserProtectsLastOperator(t *testing.T) {
	rt, cfg := opsOpen(t)
	opsAddUser(t, rt, "root", "ops")
	run := func(args ...string) error {
		cmd := &makeUserCmd{cfg: cfg}
		fs := flag.NewFlagSet(cmd.Name(), flag.ContinueOnError)
		cmd.Flags(fs)
		opsMust(t, fs.Parse(append([]string{"--email", "root@example.test", "--username", "root", "--password", "Changed!12345", "--role", "admin"}, args...)))
		var out bytes.Buffer
		return cmd.Run(context.Background(), console.New(strings.NewReader(""), &out, &out))
	}
	if err := run(); err == nil || !strings.Contains(err.Error(), "last platform operator") {
		t.Fatalf("make-user error = %v", err)
	}
	lastOperatorCount(t, rt, 1)
	h, err := rt.Handler()
	opsMust(t, err)
	opsLogin(t, h, "root")
	opsMust(t, run("--force"))
	lastOperatorCount(t, rt, 0)
}

func TestBackupRestoreProtectsLastOperator(t *testing.T) {
	for _, tenant := range []bool{false, true} {
		name := "single tenant"
		if tenant {
			name = "multiple tenants"
		}
		t.Run(name, func(t *testing.T) {
			cfg := opsTestConfig(t)
			ctx := context.Background()
			if !tenant {
				opsMust(t, os.Remove(filepath.Join(cfg.DataDir, "tenants.json")))
			} else {
				conf, err := json.Marshal(map[string]any{
					"label":       "Organization",
					"tenants":     []map[string]any{{"id": "org-a", "name": "A", "column": true}},
					"memberships": map[string][]string{"root": {"org-a"}},
				})
				opsMust(t, err)
				opsMust(t, os.WriteFile(filepath.Join(cfg.DataDir, "tenants.json"), conf, 0o640))
			}
			opsMust(t, Install(ctx, cfg, false))
			rt, err := Open(ctx, cfg)
			opsMust(t, err)
			t.Cleanup(func() { _ = rt.Close() })
			opsAddUser(t, rt, "root", "ops")

			h, err := rt.Handler()
			opsMust(t, err)
			root := opsLogin(t, h, "root")
			opsStatus(t, "confirm", root.send("POST", "/admin/api/auth/confirm", confirmBody, "", "org-a"), 200)
			created := root.send("POST", "/admin/api/plugins/backups", "{}", "", "org-a")
			opsStatus(t, "create backup", created, 201)
			var bk meta.Backup
			opsMust(t, json.Unmarshal(created.Body.Bytes(), &bk))
			if bk.Name == "" {
				t.Fatalf("backup name missing: %s", created.Body)
			}
			path := filepath.Join(cfg.DataDir, "backups", bk.Name)
			raw, err := os.ReadFile(path)
			opsMust(t, err)
			var archive map[string]any
			opsMust(t, json.Unmarshal(raw, &archive))
			delete(archive, "sha256")
			p := archive["panel"].(map[string]any)
			p["users"] = []map[string]string{{"username": "root", "name": "Root", "role": "viewer"}}
			changed, err := json.Marshal(archive)
			opsMust(t, err)
			opsMust(t, os.WriteFile(path, changed, 0o640))

			if tenant {
				// A tenant restore inserts an assignment for an account that only has
				// an authentication role.
				opsMust(t, rt.Meta.DeleteUser(ctx, "root"))
			}
			opsConflict(t, "restore", root.send("POST", "/admin/api/plugins/backups/"+bk.Name+"/restore", "{}", "", "org-a"))
			lastOperatorCount(t, rt, 1)

			opsAddUser(t, rt, "second", "ops")
			restored := root.send("POST", "/admin/api/plugins/backups/"+bk.Name+"/restore", "{}", "", "org-a")
			opsStatus(t, "restore with another operator", restored, 200)
			lastOperatorCount(t, rt, 1)
			role, err := rt.Meta.UserRole(ctx, "root")
			opsMust(t, err)
			if role != "viewer" {
				t.Fatalf("restored role = %q, want viewer", role)
			}
		})
	}
}
