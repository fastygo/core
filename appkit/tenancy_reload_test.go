package appkit

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type reloadFixture struct {
	rt     *Runtime
	cfg    Config
	path   string
	member *opsTestClient
	bearer *opsTestClient
	token  string
}

func newReloadFixture(t *testing.T) *reloadFixture {
	t.Helper()
	rt, cfg := reviewOpen(t, map[string][]string{
		"member": {"org-a", "org-b"},
		"root":   {"*"},
	})
	id := opsAddUser(t, rt, "member", "admin")
	opsAddUser(t, rt, "root", "ops")
	_, token, err := rt.Tokens.CreateToken(context.Background(), "org-b", id, "reload", []string{"records.read"}, time.Now().Add(time.Hour))
	opsMust(t, err)
	h, err := rt.Handler()
	opsMust(t, err)
	f := &reloadFixture{
		rt: rt, cfg: cfg, path: filepath.Join(cfg.DataDir, "tenants.json"),
		member: opsLogin(t, h, "member"),
		bearer: &opsTestClient{t: t, h: h, cookies: map[string]*http.Cookie{}},
		token:  token.Raw,
	}
	f.check(t, 200)
	return f
}

func (f *reloadFixture) sessionCode() int {
	return f.member.send("GET", "/admin/api/profile", "", "", "org-b").Code
}

func (f *reloadFixture) tokenCode() int {
	return f.bearer.send("POST", "/mcp", reviewMCP, f.token, "org-b").Code
}

func (f *reloadFixture) check(t *testing.T, want int) {
	t.Helper()
	opsStatus(t, "session in org-b", f.member.send("GET", "/admin/api/profile", "", "", "org-b"), want)
	opsStatus(t, "token for org-b", f.bearer.send("POST", "/mcp", reviewMCP, f.token, "org-b"), want)
}

var reloadRemoved = map[string][]string{"member": {"org-a"}, "root": {"*"}}

func TestTenantsReloadWhenFileChanges(t *testing.T) {
	f := newReloadFixture(t)
	reviewWriteTenants(t, f.cfg, reloadRemoved, 1)
	f.check(t, http.StatusForbidden)
	opsStatus(t, "remaining organization", f.member.send("GET", "/admin/api/profile", "", "", "org-a"), 200)

	reviewWriteTenants(t, f.cfg, map[string][]string{"member": {"org-a", "org-b"}, "root": {"*"}}, 2)
	f.check(t, 200)
}

func TestInvalidTenantsFileKeepsPreviousConfiguration(t *testing.T) {
	f := newReloadFixture(t)
	invalid := []string{
		"{broken",
		"null",
		"{\"tenants\":[],\"memberships\":{}}",
		"{\"tenants\":[{\"id\":\"org-a\",\"name\":\"A\",\"column\":true}],\"memberships\":{\"member\":[\"missing\"]}}",
	}
	for i, content := range invalid {
		opsMust(t, os.WriteFile(f.path, []byte(content), 0o640))
		at := time.Now().Add(time.Duration(i+1) * time.Hour)
		opsMust(t, os.Chtimes(f.path, at, at))
		f.check(t, 200)
		if err := f.rt.tenants.reload(); err == nil {
			t.Fatalf("forced reload accepted invalid configuration %q", content)
		}
		f.check(t, 200)
	}
	opsMust(t, os.Remove(f.path))
	f.check(t, 200)

	reviewWriteTenants(t, f.cfg, reloadRemoved, 10)
	f.check(t, http.StatusForbidden)
}

func TestSetTenantMembershipAppliesImmediately(t *testing.T) {
	f := newReloadFixture(t)
	before := f.rt.tenants.current.Load()
	opsMust(t, f.rt.SetTenantMembership("member", []string{"org-a"}))
	after := f.rt.tenants.current.Load()
	if before == after {
		t.Fatal("membership write did not update the in-memory configuration")
	}
	f.check(t, http.StatusForbidden)
	opsMust(t, f.rt.SetTenantMembership("member", []string{"org-a", "org-b"}))
	f.check(t, 200)

	stable := f.rt.tenants.current.Load()
	if err := f.rt.SetTenantMembership("member", []string{"unknown"}); err == nil {
		t.Fatal("unknown tenant was accepted")
	}
	if f.rt.tenants.current.Load() != stable {
		t.Fatal("invalid membership change replaced the configuration")
	}
	f.check(t, 200)
}
