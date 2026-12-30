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

// bindTenant wraps pr for the tenant of ctx and denies snapshot capabilities.
//
// The principal is deliberately NOT bound with domain.WithTenant. Store-level tenancy applies
// the tenant field to every collection, while panel column tenancy splits only collections that
// have Tenancy.Column and treats the others (contacts, audit_log, ...) as shared. Binding the
// principal hid shared records and made module writes to collections without the column fail
// (unknown field tenant_id in audit_log). Store binding needs a per-collection opt-out in
// fastygo/server first.
func (p *Panel) bindTenant(ctx context.Context, pr domain.Principal) domain.Principal {
	if p.cfg.Tenancy == nil || tenantOf(ctx) == nil || pr == nil {
		return pr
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
	if !p.tenantDefaultDone {
		if err := p.svc.SetTenantField(p.cfg.Tenancy.Column); err != nil {
			p.log.Warn("tenant field not registered", "err", err)
			return
		}
		p.tenantDefaultDone = true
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
