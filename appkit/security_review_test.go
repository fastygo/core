package appkit

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func reviewConfig(t *testing.T, memberships map[string][]string) Config {
	t.Helper()
	cfg := opsTestConfig(t)
	reviewWriteTenants(t, cfg, memberships, 0)
	return cfg
}

func reviewWriteTenants(t *testing.T, cfg Config, memberships map[string][]string, stamp int) {
	t.Helper()
	path := filepath.Join(cfg.DataDir, "tenants.json")
	b, err := json.Marshal(map[string]any{
		"label": "Organization",
		"tenants": []map[string]any{
			{"id": "org-a", "name": "A", "column": true},
			{"id": "org-b", "name": "B", "column": true},
		},
		"memberships": memberships,
	})
	opsMust(t, err)
	opsMust(t, os.WriteFile(path, b, 0o640))
	if stamp != 0 {
		at := time.Now().Add(time.Duration(stamp) * time.Hour)
		opsMust(t, os.Chtimes(path, at, at))
	}
}

func reviewOpen(t *testing.T, memberships map[string][]string) (*Runtime, Config) {
	t.Helper()
	cfg := reviewConfig(t, memberships)
	ctx := context.Background()
	opsMust(t, Install(ctx, cfg, false))
	rt, err := Open(ctx, cfg)
	opsMust(t, err)
	t.Cleanup(func() { _ = rt.Close() })
	return rt, cfg
}

var reviewMCP = string(mustJSON(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "datasets.list", "arguments": map[string]any{}}}))

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func reviewDenied(t *testing.T, label string, code int, body string) {
	t.Helper()
	if code != http.StatusForbidden && code != http.StatusConflict && code != http.StatusUnauthorized {
		t.Fatalf("%s: status %d, want denial; body %s", label, code, body)
	}
}

func TestRevokingOpsEndsCrossOrgImpersonation(t *testing.T) {
	for _, shared := range []bool{false, true} {
		name := "different organizations"
		if shared {
			name = "shared organization"
		}
		t.Run(name, func(t *testing.T) {
			bob := []string{"org-b"}
			if shared {
				bob = []string{"org-a", "org-b"}
			}
			rt, cfg := reviewOpen(t, map[string][]string{"boss": {"org-a"}, "bob": bob, "root": {"*"}})
			opsAddUser(t, rt, "boss", "ops,admin")
			opsAddUser(t, rt, "bob", "editor")
			opsAddUser(t, rt, "root", "ops")
			h, err := rt.Handler()
			opsMust(t, err)
			boss := opsLogin(t, h, "boss")
			imp := boss.send("POST", "/admin/api/plugins/impersonate", `{"username":"bob"}`, "", "org-a")
			opsStatus(t, "impersonate bob", imp, 200)
			opsStatus(t, "switch as bob", boss.send("POST", "/admin/api/tenant", `{"id":"org-b"}`, "", "org-a"), 200)
			opsStatus(t, "MCP read before revocation", boss.send("POST", "/mcp", reviewMCP, "", "org-b"), 200)

			_, err = runOpsCLI(cfg, "revoke", "--username", "boss", "--role", "ops")
			opsMust(t, err)

			mcp := boss.send("POST", "/mcp", reviewMCP, "", "org-b")
			deniedSwitch := boss.send("POST", "/admin/api/tenant", `{"id":"org-b"}`, "", "org-b")
			me := boss.send("GET", "/admin/api/meta", "", "", "")
			opsStatus(t, "same session", me, 200)
			if shared {
				left := boss.send("POST", "/admin/api/plugins/impersonate/leave", "{}", "", "org-b")
				if left.Code != 200 {
					// The impersonated session may have fallen back to another organization.
					opsStatus(t, "leave shared impersonation", boss.send("POST", "/admin/api/plugins/impersonate/leave", "{}", "", "org-a"), 200)
				}
				return
			}
			reviewDenied(t, "MCP read of org-b", mcp.Code, mcp.Body.String())
			if deniedSwitch.Code != http.StatusForbidden {
				t.Fatalf("switch to org-b: %d %s", deniedSwitch.Code, deniedSwitch.Body)
			}
			left := boss.send("POST", "/admin/api/plugins/impersonate/leave", "{}", "", "org-a")
			opsStatus(t, "impersonation already ended", left, 400)
			restart := boss.send("POST", "/admin/api/plugins/impersonate", `{"username":"bob"}`, "", "org-a")
			opsStatus(t, "cannot restart cross-org impersonation", restart, 403)
		})
	}
}

func TestUserAPISynchronizesAuthenticationRoles(t *testing.T) {
	rt, _ := opsOpen(t)
	ctx := context.Background()
	opsAddUser(t, rt, "owner", "ops,admin")
	opsAddUser(t, rt, "root", "ops")
	h, err := rt.Handler()
	opsMust(t, err)
	root := opsLogin(t, h, "root")
	opsStatus(t, "confirm", root.send("POST", "/admin/api/auth/confirm", confirmBody, "", "org-a"), 200)

	check := func(user, want string) {
		t.Helper()
		p, err := rt.Meta.UserRole(ctx, user)
		opsMust(t, err)
		var a string
		opsMust(t, rt.auth.db.QueryRowContext(ctx, "SELECT role FROM users WHERE email = ?", user+"@example.test").Scan(&a))
		if p != want || a != want {
			t.Fatalf("%s roles: panel %q, authentication %q, want both %q", user, p, a, want)
		}
	}
	opsStatus(t, "revoke ops", putOpsUser(t, rt, root, "owner", map[string]any{"name": "Owner", "roles": []string{"admin"}}), 200)
	check("owner", "admin")
	opsStatus(t, "grant ops", putOpsUser(t, rt, root, "owner", map[string]any{"name": "Owner", "roles": []string{"ops", "admin"}}), 200)
	check("owner", "ops,admin")
	opsStatus(t, "revoke again", putOpsUser(t, rt, root, "owner", map[string]any{"name": "Owner", "roles": []string{"admin"}}), 200)

	opsConflict(t, "last operator", putOpsUser(t, rt, root, "root", map[string]any{"name": "Root", "roles": []string{"admin"}}))
	check("root", "ops")

	_, err = rt.auth.db.ExecContext(ctx, "CREATE TRIGGER reject_role_change BEFORE UPDATE OF role ON users BEGIN SELECT RAISE(ABORT, 'rejected'); END")
	opsMust(t, err)
	failed := putOpsUser(t, rt, root, "owner", map[string]any{"name": "Owner", "roles": []string{"editor"}})
	opsStatus(t, "authentication write failure", failed, 500)
	check("owner", "admin")
	_, err = rt.auth.db.ExecContext(ctx, "DROP TRIGGER reject_role_change")
	opsMust(t, err)

	// Stale requests must not change either store.
	_, err = rt.Meta.PutUserSyncedIfMatch(ctx, "owner", "Owner", "viewer", "stale")
	if err == nil {
		t.Fatal("stale update succeeded")
	}
	check("owner", "admin")
}
