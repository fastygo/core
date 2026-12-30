package panel

import (
	"context"

	"github.com/fastygo/core/schema"
)

// checkMediaFields requires a media attachment field to hold the digest of an upload
// that belongs to the active tenant, so a record cannot point at another tenant's file.
func (p *Panel) checkMediaFields(ctx context.Context, res schema.Resource, data map[string]any) map[string]string {
	errs := map[string]string{}
	for _, f := range res.Fields {
		v, ok := data[f.Name]
		if !ok || v == nil || v == "" {
			continue
		}
		switch f.Control {
		case "media":
			digest, ok := v.(string)
			if !ok || !p.tenantHasMedia(ctx, digest) {
				errs[f.Name] = "media"
			}
		case "gallery":
			items, ok := toStringSlice(v)
			if !ok {
				errs[f.Name] = "media"
				continue
			}
			for _, digest := range items {
				if digest == "" || !p.tenantHasMedia(ctx, digest) {
					errs[f.Name] = "media"
					break
				}
			}
		case "repeater":
			arr, ok := v.([]any)
			if !ok {
				errs[f.Name] = "repeater"
				continue
			}
			for _, item := range arr {
				if _, isMap := item.(map[string]any); !isMap {
					errs[f.Name] = "repeater"
					break
				}
			}
		}
	}
	return errs
}

func toStringSlice(v any) ([]string, bool) {
	switch x := v.(type) {
	case []string:
		return x, true
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}

// tenantHasMedia reports whether the active tenant has an upload with this digest.
// Media records without a tenant are legacy or unowned: only callers outside a tenant
// (offline or single-tenant administration) may attach them.
func (p *Panel) tenantHasMedia(ctx context.Context, digest string) bool {
	recs, err := p.mediaRecords(ctx)
	if err != nil {
		return false
	}
	tid := activeTenantID(ctx)
	inTenant := p.cfg.Tenancy != nil && tenantOf(ctx) != nil
	for _, rec := range recs {
		if str(rec.Data["digest"]) != digest {
			continue
		}
		owner := str(rec.Data["tenant"])
		if owner == tid || (owner == "" && !inTenant) {
			return true
		}
	}
	return false
}
