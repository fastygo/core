//go:build unix

package appkit

import (
	"net/http"
	"os"
	"syscall"
	"testing"
	"time"
)

func waitReload(t *testing.T, r *tenantsReloader, changed func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !changed() {
		if time.Now().After(deadline) {
			t.Fatal("SIGHUP did not reload the tenants configuration")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTenantsReloadOnSIGHUP(t *testing.T) {
	f := newReloadFixture(t)
	original, err := os.Stat(f.path)
	opsMust(t, err)

	// Keep the modification time unchanged so only the signal can trigger a reload.
	writeSameTime := func(data []byte) {
		opsMust(t, os.WriteFile(f.path, data, 0o640))
		opsMust(t, os.Chtimes(f.path, original.ModTime(), original.ModTime()))
	}
	reviewWriteTenants(t, f.cfg, reloadRemoved, 0)
	data, err := os.ReadFile(f.path)
	opsMust(t, err)
	writeSameTime(data)

	before := f.rt.tenants.current.Load()
	opsMust(t, syscall.Kill(os.Getpid(), syscall.SIGHUP))
	waitReload(t, f.rt.tenants, func() bool { return f.rt.tenants.current.Load() != before })
	opsStatus(t, "session in org-b", f.member.send("GET", "/admin/api/profile", "", "", "org-b"), http.StatusForbidden)
	opsStatus(t, "token for org-b", f.bearer.send("POST", "/mcp", reviewMCP, f.token, "org-b"), http.StatusForbidden)

	current := f.rt.tenants.current.Load()
	opsMust(t, os.WriteFile(f.path, []byte("{broken"), 0o640))
	opsMust(t, syscall.Kill(os.Getpid(), syscall.SIGHUP))
	waitReload(t, f.rt.tenants, func() bool {
		f.rt.tenants.mu.Lock()
		defer f.rt.tenants.mu.Unlock()
		info, err := os.Stat(f.path)
		return err == nil && sameTenantsFile(f.rt.tenants.seen, info)
	})
	if f.rt.tenants.current.Load() != current {
		t.Fatal("invalid file replaced the previous configuration after SIGHUP")
	}
	f.check(t, http.StatusForbidden)
}
