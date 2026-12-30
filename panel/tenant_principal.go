package panel

import (
	"context"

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

// bindTenant wraps pr for the tenant of ctx. With column tenancy the principal is also bound to
// the active tenant ID, so the store filters records by the tenant field.
func (p *Panel) bindTenant(ctx context.Context, pr domain.Principal) domain.Principal {
	if p.cfg.Tenancy == nil || tenantOf(ctx) == nil || pr == nil {
		return pr
	}
	if col := p.cfg.Tenancy.Column; col != "" {
		pr = domain.WithTenant(pr, activeTenantID(ctx))
	}
	return tenantPrincipal{Principal: pr}
}

// registerTenantField tells fastygo/server which record field holds the tenant of a collection,
// so store-level tenancy filters on the same field the panel uses (Tenancy.Column).
func (p *Panel) registerTenantField(_ context.Context, res schema.Resource) {
	if p.cfg.Tenancy == nil || p.cfg.Tenancy.Column == "" {
		return
	}
	if _, ok := res.Field(p.cfg.Tenancy.Column); !ok {
		return
	}
	key := res.Dataset + "/" + res.Collection
	p.tenantFieldsMu.Lock()
	defer p.tenantFieldsMu.Unlock()
	if p.tenantFieldsDone[key] {
		return
	}
	if err := p.svc.SetCollectionTenantField(res.Dataset, res.Collection, p.cfg.Tenancy.Column); err != nil {
		p.log.Warn("tenant field not registered", "resource", key, "err", err)
		return
	}
	if p.tenantFieldsDone == nil {
		p.tenantFieldsDone = map[string]bool{}
	}
	p.tenantFieldsDone[key] = true
}
