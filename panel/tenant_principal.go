package panel

import (
	"context"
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
// so fastygo/server filters records of collections split by Tenancy.Column. The default tenant
// field is disabled (SetTenantField("")), so every other collection stays shared.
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

// syncTenantCollections registers the tenant field of every collection that has Tenancy.Column
// and marks truly shared collections (reference contacts, ...) as shared. Collections that hold
// tenant data without the column (audit_log, activities, tasks, intake) get the column added and
// backfilled first, then are scoped too. Media metadata is scoped on its own tenant field. It runs before a
// tenant-bound principal is handed out and repeats when the set of datasets changes.
func (p *Panel) syncTenantCollections(ctx context.Context) {
	if p.svc == nil {
		return
	}
	col := p.cfg.Tenancy.Column
	ds, err := p.svc.ListDatasets(ctx, domain.OfflinePrincipal{})
	if err != nil {
		p.log.Warn("tenant collections not registered", "err", err)
		return
	}
	want := map[string]string{}
	for _, d := range ds {
		if len(d.EntityModel) == 0 {
			continue
		}
		rs, err := schema.Resources(d.ID, d.EntityModel)
		if err != nil {
			continue
		}
		split := map[string]bool{}
		for _, res := range rs {
			if _, ok := res.Field(col); ok {
				split[res.Collection] = true
			}
		}
		if len(split) > 0 {
			for _, res := range rs {
				if split[res.Collection] || !tenantBearing(res, split) {
					continue
				}
				if nd, ok := p.ensureTenantColumn(ctx, d, res, split); ok {
					d = nd
					split[res.Collection] = true
				}
			}
		}
		for _, res := range rs {
			field := ""
			if split[res.Collection] {
				field = col
			}
			if d.ID == p.mediaDataset() && res.Collection == mediaCollection {
				if _, ok := res.Field("tenant"); ok {
					field = "tenant"
				}
			}
			want[res.Dataset+"/"+res.Collection] = field
		}
	}
	p.tenantFieldsMu.Lock()
	defer p.tenantFieldsMu.Unlock()
	if !p.tenantDefaultDone {
		if err := p.svc.SetTenantField(""); err != nil {
			p.log.Warn("default tenant field not disabled", "err", err)
			return
		}
		p.tenantDefaultDone = true
	}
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
}
