package panel

import (
	"context"
	"encoding/json"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/schema"
)

// tenantBearing reports whether a collection without Tenancy.Column still holds tenant data:
// it references a tenant-split collection (activities.dealId, tasks.dealId), or it is a CRM
// log or inbound collection keyed by record id (audit_log.entityId, intake.promotedDealId).
func tenantBearing(res schema.Resource, split map[string]bool) bool {
	for _, f := range res.Fields {
		if f.Target != "" && f.Target != res.Collection && split[f.Target] {
			return true
		}
	}
	switch res.Collection {
	case "audit_log":
		return true
	case "intake":
		return true
	}
	return false
}

// ensureTenantColumn adds Tenancy.Column to a tenant-bearing collection that lacks it and
// backfills existing rows from the tenant-split record they reference. Rows whose owner cannot
// be determined stay without the column and are hidden from tenant principals.
func (p *Panel) ensureTenantColumn(ctx context.Context, d domain.Dataset, res schema.Resource, split map[string]bool) (domain.Dataset, bool) {
	col := p.cfg.Tenancy.Column
	var model map[string]any
	if json.Unmarshal(d.EntityModel, &model) != nil {
		return d, false
	}
	cols, _ := model["collections"].([]any)
	changed := false
	for _, c := range cols {
		cm, _ := c.(map[string]any)
		if cm["name"] != res.Collection {
			continue
		}
		fields, _ := cm["fields"].([]any)
		fields = append(fields, map[string]any{"name": col, "type": "string"})
		cm["fields"] = fields
		changed = true
	}
	if !changed {
		return d, false
	}
	raw, err := json.Marshal(model)
	if err != nil {
		return d, false
	}
	nd := d
	nd.EntityModel = raw
	nd.EntityFingerprint = ""
	updated, err := p.svc.CreateDataset(ctx, domain.OfflinePrincipal{}, nd)
	if err != nil {
		p.log.Warn("tenant column migration failed", "resource", res.Key(), "err", err)
		return d, false
	}
	p.backfillTenantColumn(ctx, res, split)
	return updated, true
}

func (p *Panel) backfillTenantColumn(ctx context.Context, res schema.Resource, split map[string]bool) {
	col := p.cfg.Tenancy.Column
	admin := domain.OfflinePrincipal{}
	recs, err := p.svc.ListRecords(ctx, admin, res.Dataset, res.Collection)
	if err != nil {
		return
	}
	refs := []string{}
	for _, f := range res.Fields {
		if f.Target != "" && split[f.Target] {
			refs = append(refs, f.Name)
		}
	}
	for _, name := range []string{"entityId", "recordId", "promotedDealId", "dealId"} {
		if _, ok := res.Field(name); ok {
			refs = append(refs, name)
		}
	}
	for _, rec := range recs {
		if str(rec.Data[col]) != "" {
			continue
		}
		owner := ""
		for _, ref := range refs {
			id := str(rec.Data[ref])
			if id == "" {
				continue
			}
			for target := range split {
				if tr, err := p.svc.GetRecord(ctx, admin, res.Dataset, target, id); err == nil {
					if v := str(tr.Data[col]); v != "" {
						owner = v
						break
					}
				}
			}
			if owner != "" {
				break
			}
		}
		if owner == "" {
			continue
		}
		if _, err := p.svc.PatchRecord(ctx, admin, res.Dataset, res.Collection, rec.ID, map[string]any{col: owner}, rec.Version); err != nil {
			p.log.Warn("tenant column backfill failed", "resource", res.Key(), "id", rec.ID, "err", err)
		}
	}
}
