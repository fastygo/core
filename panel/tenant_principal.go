package panel

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/fastygo/core/schema"
	"github.com/fastygo/server/pkg/domain"
)

// tenantPrincipal is a panel principal acting inside one tenant. Snapshot export, snapshot apply
// and sync are not tenant-filtered in fastygo/server, so snapshot capabilities are always denied
// to tenant principals, even when their role is admin.
type tenantPrincipal struct {
	domain.Principal
}

func denySnapshot(cap domain.Capability) bool {
	return cap == domain.CapSnapshotRead || cap == domain.CapSnapshotWrite
}

func (p tenantPrincipal) Has(cap domain.Capability) bool {
	return !denySnapshot(cap) && p.Principal.Has(cap)
}

func (p tenantPrincipal) HasOn(datasetID string, cap domain.Capability) bool {
	return !denySnapshot(cap) && domain.CanOn(p.Principal, datasetID, cap)
}

func (p tenantPrincipal) TenantID() string { return domain.PrincipalTenant(p.Principal) }

// bindTenant wraps pr for the tenant of ctx and denies snapshot capabilities.
// With column tenancy the principal is also bound to the active tenant with domain.WithTenant,
// so fastygo/server filters records. Every collection is registered either as tenant-scoped or
// as explicitly shared before the principal is returned.
func (p *Panel) bindTenant(ctx context.Context, pr domain.Principal) domain.Principal {
	if p.cfg.Tenancy == nil || tenantOf(ctx) == nil || pr == nil {
		return pr
	}
	if p.cfg.Tenancy.Column != "" {
		p.syncTenantCollections(ctx)
		pr = domain.WithTenant(pr, activeTenantID(ctx))
	}
	return tenantPrincipal{Principal: pr}
}

// syncTenantCollections registers every collection of every dataset. Under column tenancy each
// collection is tenant-scoped unless Tenancy.TenantScoped explicitly marks it shared. A scoped
// collection without Tenancy.Column gets the column added and backfilled first. Media metadata is
// scoped on its own tenant field. It runs before a tenant-bound principal is handed out and repeats
// when the set of datasets changes.
func (p *Panel) syncTenantCollections(ctx context.Context) {
	if p.svc == nil {
		return
	}
	col := p.cfg.Tenancy.Column
	// Disable the default tenant field before registering collections; strict mode is enabled
	// once every known collection has been registered.
	p.tenantFieldsMu.Lock()
	if !p.tenantDefaultDone {
		if err := p.svc.SetTenantField(""); err != nil {
			p.tenantFieldsMu.Unlock()
			p.log.Warn("default tenant field not disabled", "err", err)
			return
		}
		p.tenantDefaultDone = true
	}
	p.tenantFieldsMu.Unlock()
	ds, err := p.svc.ListDatasets(ctx, domain.OfflinePrincipal{})
	if err != nil {
		p.log.Warn("tenant collections not registered", "err", err)
		// Fail closed even when the collections cannot be listed.
		p.svc.SetTenantStrict(true)
		return
	}
	want := map[string]string{}
	for _, d := range ds {
		if len(d.EntityModel) == 0 {
			continue
		}
		rs, err := schema.Resources(d.ID, d.EntityModel)
		if err != nil {
			// Fail closed: scope every collection the raw model names.
			var raw struct {
				Collections []struct {
					Name string `json:"name"`
				} `json:"collections"`
			}
			_ = json.Unmarshal(d.EntityModel, &raw)
			for _, c := range raw.Collections {
				want[d.ID+"/"+c.Name] = col
			}
			continue
		}
		// Backfill sources are collections that already carry the tenant column.
		split := map[string]bool{}
		for _, res := range rs {
			if _, ok := res.Field(col); ok && p.cfg.Tenancy.collectionTenantScoped(d.ID, res.Collection) {
				split[res.Collection] = true
			}
		}
		for _, res := range rs {
			key := res.Dataset + "/" + res.Collection
			if d.ID == p.mediaDataset() && res.Collection == mediaCollection {
				if _, ok := res.Field("tenant"); ok {
					want[key] = "tenant"
				} else {
					want[key] = col
				}
				continue
			}
			if !p.cfg.Tenancy.collectionTenantScoped(d.ID, res.Collection) {
				want[key] = ""
				continue
			}
			if _, ok := res.Field(col); !ok {
				if nd, ok := p.ensureTenantColumn(ctx, d, res, split); ok {
					d = nd
				}
			}
			// Even if the migration failed, scope the collection: rows without the field stay hidden.
			want[key] = col
		}
	}
	p.tenantFieldsMu.Lock()
	defer p.tenantFieldsMu.Unlock()
	for key, field := range want {
		if prev, ok := p.tenantFieldsDone[key]; ok && prev == field {
			continue
		}
		dsID, collection, _ := strings.Cut(key, "/")
		var err error
		if field == "" {
			err = p.svc.SetCollectionShared(dsID, collection)
		} else {
			err = p.svc.SetCollectionTenantField(dsID, collection, field)
		}
		if err != nil {
			p.log.Warn("tenant field not registered", "resource", key, "err", err)
			continue
		}
		if p.tenantFieldsDone == nil {
			p.tenantFieldsDone = map[string]string{}
		}
		p.tenantFieldsDone[key] = field
	}
	p.svc.SetTenantStrict(true)
}

// resourceTenantField applies the tenant column to a resource unless Tenancy.TenantScoped
// explicitly marks the collection shared.
func (p *Panel) resourceTenantField(ctx context.Context, res schema.Resource) schema.Resource {
	if p.cfg.Tenancy != nil && !p.cfg.Tenancy.collectionTenantScoped(res.Dataset, res.Collection) {
		return res
	}
	return applyTenantField(ctx, res)
}
