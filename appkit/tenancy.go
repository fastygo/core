package appkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/panel"
)

// TenancyProvider resolves panel tenancy and optional tenant-specific datasets.
type TenancyProvider interface {
	Tenancy(ctx context.Context, tenantScoped map[string]bool) (*panel.Tenancy, error)
	Datasets() []string
}

// TenantsConfig defines production organizations and per-user tenant memberships.
// Loaded from ADMINITY_TENANTS_CONFIG or <data>/tenants.json when present.
type TenantsConfig struct {
	Label       string              `json:"label,omitempty"`
	Column      string              `json:"column,omitempty"`
	Tenants     []TenantConfigEntry `json:"tenants"`
	Memberships map[string][]string `json:"memberships"`
}

// TenantConfigEntry defines one organization (tenant).
type TenantConfigEntry struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Datasets []string `json:"datasets,omitempty"`
	Column   bool     `json:"column,omitempty"`
}

// LoadTenantsFile loads a TenantsConfig from ADMINITY_TENANTS_CONFIG or <dataDir>/tenants.json.
// Returns (nil, nil) when no explicit path is set and <dataDir>/tenants.json does not exist.

func columnTenantID(c *TenantsConfig) string {
	if c == nil {
		return ""
	}
	for _, t := range c.Tenants {
		if t.Column {
			return t.ID
		}
	}
	return ""
}

func stampDemoColumnTenant(ctx context.Context, rt *Runtime, tenantID, column string) error {
	if rt == nil || rt.SQLStore == nil || tenantID == "" || column == "" {
		return nil
	}
	rows, err := rt.SQLStore.DB().QueryContext(ctx, "SELECT dataset_id, collection, id, data_json FROM fastygo_records")
	if err != nil {
		return err
	}
	type row struct{ ds, col, id, data string }
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.ds, &r.col, &r.id, &r.data); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()
	for _, r := range list {
		var data map[string]any
		if err := json.Unmarshal([]byte(r.data), &data); err != nil {
			continue
		}
		if v, _ := data[column].(string); v != "" {
			continue
		}
		data[column] = tenantID
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := rt.SQLStore.DB().ExecContext(ctx, "UPDATE fastygo_records SET data_json = ?, tenant_key = ? WHERE dataset_id = ? AND collection = ? AND id = ?", string(raw), tenantID, r.ds, r.col, r.id); err != nil {
			return err
		}
	}
	return nil
}

func LoadTenantsFile(dataDir string) (*TenantsConfig, error) {
	path := strings.TrimSpace(os.Getenv("ADMINITY_TENANTS_CONFIG"))
	explicit := path != ""
	if !explicit {
		path = filepath.Join(dataDir, "tenants.json")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !explicit && errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read tenants config %s: %w", path, err)
	}
	return ParseTenantsConfig(raw, path)
}

// ParseTenantsConfig parses and validates a JSON TenantsConfig.
func ParseTenantsConfig(raw []byte, source string) (*TenantsConfig, error) {
	var cfg TenantsConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse tenants config %s: %w", source, err)
	}
	if len(cfg.Tenants) == 0 {
		return nil, fmt.Errorf("tenants config %s: at least one tenant is required", source)
	}
	seen := make(map[string]bool, len(cfg.Tenants))
	for i := range cfg.Tenants {
		t := &cfg.Tenants[i]
		t.ID = strings.TrimSpace(t.ID)
		t.Name = strings.TrimSpace(t.Name)
		if t.ID == "" || t.Name == "" {
			return nil, fmt.Errorf("tenants config %s: tenant[%d] requires non-empty id and name", source, i)
		}
		if seen[t.ID] {
			return nil, fmt.Errorf("tenants config %s: duplicate tenant id %q", source, t.ID)
		}
		seen[t.ID] = true
		if len(t.Datasets) == 0 && !t.Column {
			return nil, fmt.Errorf("tenants config %s: tenant %q must specify datasets or column: true", source, t.ID)
		}
	}
	for user, ids := range cfg.Memberships {
		for _, id := range ids {
			if id != "*" && !seen[id] {
				return nil, fmt.Errorf("tenants config %s: membership for %q references unknown tenant %q", source, user, id)
			}
		}
	}
	if strings.TrimSpace(cfg.Label) == "" {
		cfg.Label = "Organization"
	}
	return &cfg, nil
}

// Datasets returns all unique dataset IDs declared by tenants in this config.
func (c *TenantsConfig) Datasets() []string {
	if c == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, t := range c.Tenants {
		for _, ds := range t.Datasets {
			ds = strings.TrimSpace(ds)
			if ds != "" && !seen[ds] {
				seen[ds] = true
				out = append(out, ds)
			}
		}
		if t.Column && !seen["sales"] {
			seen["sales"] = true
			out = append(out, "sales")
		}
	}
	return out
}

// Tenancy implements TenancyProvider.
func (c *TenantsConfig) Tenancy(_ context.Context, tenantScoped map[string]bool) (*panel.Tenancy, error) {
	if c == nil {
		return nil, nil
	}
	byID := make(map[string]panel.Tenant, len(c.Tenants))
	all := make([]panel.Tenant, 0, len(c.Tenants))
	for _, t := range c.Tenants {
		pt := panel.Tenant{
			ID:       t.ID,
			Name:     t.Name,
			Datasets: append([]string(nil), t.Datasets...),
		}
		byID[t.ID] = pt
		all = append(all, pt)
	}
	members := make(map[string][]string, len(c.Memberships))
	for k, v := range c.Memberships {
		members[strings.ToLower(strings.TrimSpace(k))] = v
	}
	col := strings.TrimSpace(c.Column)
	if col == "" {
		for _, t := range c.Tenants {
			if t.Column {
				col = "tenant_id"
				break
			}
		}
	}
	return &panel.Tenancy{
		Label:        c.Label,
		Column:       col,
		TenantScoped: tenantScoped,
		All: func(_ context.Context) []panel.Tenant {
			return append([]panel.Tenant(nil), all...)
		},
		Of: func(_ context.Context, s meta.Session) []panel.Tenant {
			ids := members[strings.ToLower(strings.TrimSpace(s.Username))]
			if len(ids) == 0 && s.Email != "" {
				ids = members[strings.ToLower(strings.TrimSpace(s.Email))]
			}
			if len(ids) == 0 {
				if panel.IsOps(s.Role) {
					return append([]panel.Tenant(nil), all...)
				}
				return nil
			}
			var out []panel.Tenant
			seen := map[string]bool{}
			for _, id := range ids {
				if id == "*" {
					return append([]panel.Tenant(nil), all...)
				}
				if pt, ok := byID[id]; ok && !seen[id] {
					seen[id] = true
					out = append(out, pt)
				}
			}
			return out
		},
	}, nil
}
