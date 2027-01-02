package appkit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

type tenantsReloader struct {
	mu           sync.Mutex
	membershipMu sync.Mutex
	path         string
	column       string
	scoped       map[string]bool
	seen         os.FileInfo
	missing      bool
	current      atomic.Pointer[panel.Tenancy]
}

func tenantsPath(dataDir string) string {
	if path := strings.TrimSpace(os.Getenv("ADMINITY_TENANTS_CONFIG")); path != "" {
		return path
	}
	return filepath.Join(dataDir, "tenants.json")
}

func newTenantsReloader(ctx context.Context, path string, initial os.FileInfo, cfg *TenantsConfig, scoped map[string]bool) (*tenantsReloader, *panel.Tenancy, error) {
	first, err := cfg.Tenancy(ctx, scoped)
	if err != nil {
		return nil, nil, err
	}
	r := &tenantsReloader{path: path, column: first.Column, scoped: scoped, seen: initial}
	r.current.Store(first)
	out := *first
	out.Of = func(ctx context.Context, s meta.Session) []panel.Tenant {
		return r.get().Of(ctx, s)
	}
	out.All = func(ctx context.Context) []panel.Tenant {
		return r.get().All(ctx)
	}
	return r, &out, nil
}

func sameTenantsFile(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.ModTime().Equal(b.ModTime()) && a.Size() == b.Size() && os.SameFile(a, b)
}

func (r *tenantsReloader) get() *panel.Tenancy {
	r.mu.Lock()
	defer r.mu.Unlock()
	info, err := os.Stat(r.path)
	if err != nil {
		if !r.missing {
			_ = r.reloadLocked()
		}
	} else if r.missing || !sameTenantsFile(r.seen, info) {
		_ = r.reloadLocked()
	}
	return r.current.Load()
}

func (r *tenantsReloader) reload() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reloadLocked()
}

// reloadLocked is the common loader for file changes, SIGHUP and local writes.
func (r *tenantsReloader) reloadLocked() error {
	info, statErr := os.Stat(r.path)
	var next *panel.Tenancy
	err := statErr
	if err == nil {
		var raw []byte
		raw, err = os.ReadFile(r.path)
		if err == nil {
			var cfg *TenantsConfig
			cfg, err = ParseTenantsConfig(raw, r.path)
			if err == nil {
				next, err = cfg.Tenancy(context.Background(), r.scoped)
			}
		}
	}
	if err == nil && next.Column != r.column {
		err = fmt.Errorf("tenants config %s: changing the tenant column requires a restart", r.path)
	}
	r.seen = info
	r.missing = statErr != nil
	if err != nil {
		slog.Error("Could not reload tenants configuration; keeping the previous configuration", "path", r.path, "error", err)
		return err
	}
	r.current.Store(next)
	return nil
}

// UpdateTenantsConfig validates and atomically writes a complete tenants
// configuration, then immediately applies it to the running application.
// Modules that change memberships through a UI or API should use this method.
func (rt *Runtime) UpdateTenantsConfig(cfg TenantsConfig) error {
	r := rt.tenants
	if r == nil {
		return fmt.Errorf("this application does not load its tenants from a configuration file")
	}
	raw, err := marshalTenants(cfg)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	next, err := ParseTenantsConfig(raw, r.path)
	if err != nil {
		return err
	}
	ten, err := next.Tenancy(context.Background(), r.scoped)
	if err != nil {
		return err
	}
	if ten.Column != r.column {
		return fmt.Errorf("tenants config %s: changing the tenant column requires a restart", r.path)
	}
	path := r.path
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	mode := os.FileMode(0o640)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tenants-*.json")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return r.reloadLocked()
}

// SetTenantMembership replaces one user's organization memberships.
// An empty list removes the membership entry.
func (rt *Runtime) SetTenantMembership(user string, tenants []string) error {
	r := rt.tenants
	if r == nil {
		return fmt.Errorf("this application does not load its tenants from a configuration file")
	}
	user = strings.TrimSpace(user)
	if user == "" {
		return fmt.Errorf("username is required")
	}
	r.membershipMu.Lock()
	defer r.membershipMu.Unlock()
	raw, err := os.ReadFile(r.path)
	if err != nil {
		return err
	}
	cfg, err := ParseTenantsConfig(raw, r.path)
	if err != nil {
		return err
	}
	if cfg.Memberships == nil {
		cfg.Memberships = map[string][]string{}
	}
	for k := range cfg.Memberships {
		if strings.EqualFold(strings.TrimSpace(k), user) {
			delete(cfg.Memberships, k)
		}
	}
	if len(tenants) > 0 {
		cfg.Memberships[user] = append([]string(nil), tenants...)
	}
	return rt.UpdateTenantsConfig(*cfg)
}

func marshalTenants(cfg TenantsConfig) ([]byte, error) {
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}
