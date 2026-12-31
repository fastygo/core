package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"strings"

	"github.com/fastygo/server/pkg/domain"
)

func (p *Panel) optionalUniqueFields(ctx context.Context, ds, collection string) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	if p.svc == nil {
		return out
	}
	col, ok := p.datasetCollection(ctx, ds, collection)
	if !ok {
		return out
	}
	add := func(name, mode string) {
		f, found := col.FieldByName(name)
		if !found {
			for _, candidate := range col.Fields {
				if candidate.ForeignKey != "" && candidate.ForeignKey == name {
					f, found = candidate, true
					break
				}
			}
		}
		if !found || f.Required || p.isUniqueTenantField(ds, collection, f.Name) {
			return
		}
		for _, key := range []string{f.Name, f.ForeignKey} {
			if key == "" {
				continue
			}
			if out[key] == nil {
				out[key] = map[string]bool{}
			}
			out[key][mode] = true
		}
	}
	addFields := func(spec domain.IndexSpec) {
		if !spec.Unique || spec.Collection != collection {
			return
		}
		for _, f := range spec.Fields {
			add(f, spec.Normalize[f])
		}
	}
	for _, spec := range col.UniqueWithIndexes() {
		addFields(spec)
	}
	for _, f := range col.Fields {
		if f.Unique {
			add(f.Name, domain.NormalizeNone)
		}
	}
	for _, idx := range col.Indexes {
		if idx.Unique {
			for _, f := range idx.Fields {
				add(f, domain.NormalizeNone)
			}
		}
	}
	if p.cfg.IndexLister != nil {
		if specs, err := p.cfg.IndexLister(ctx, ds); err == nil {
			for _, spec := range specs {
				addFields(spec)
			}
		} else {
			p.log.Warn("could not list unique indexes", "dataset", ds, "error", err)
		}
	}
	return out
}

func (p *Panel) isUniqueTenantField(ds, collection, field string) bool {
	if p.cfg.Tenancy == nil || p.cfg.Tenancy.Column == "" {
		return false
	}
	if ds == p.mediaDataset() && collection == mediaCollection {
		return field == "tenant"
	}
	return field == p.cfg.Tenancy.Column && p.cfg.Tenancy.collectionTenantScoped(ds, collection)
}

func emptyUniqueValue(v any, modes map[string]bool) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	if s == "" {
		return true
	}
	for mode := range modes {
		if mode == domain.NormalizeLower && domain.NormalizeValue(mode, s) == "" {
			return true
		}
	}
	return false
}

// normalizeUniqueEmpty clears optional unique fields set to an empty string.
// A create omits the field; a patch stores null so the existing value is cleared.
func (p *Panel) normalizeUniqueEmpty(ctx context.Context, ds, collection string, data map[string]any, patch bool) (map[string]any, bool) {
	possible := false
	for _, v := range data {
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			possible = true
			break
		}
	}
	if !possible {
		return data, false
	}
	fields := p.optionalUniqueFields(ctx, ds, collection)
	var out map[string]any
	for k, modes := range fields {
		if v, ok := data[k]; ok && emptyUniqueValue(v, modes) {
			if out == nil {
				out = maps.Clone(data)
			}
			if patch {
				out[k] = nil
			} else {
				delete(out, k)
			}
		}
	}
	if out == nil {
		return data, false
	}
	return out, true
}

func (p *Panel) uniqueData(ctx context.Context, ds, collection string, data map[string]any, patch bool) map[string]any {
	out, _ := p.normalizeUniqueEmpty(ctx, ds, collection, data, patch)
	return out
}

// SubmitIntake submits an intake envelope, normalizing empty optional unique fields first.
func (p *Panel) SubmitIntake(ctx context.Context, principal domain.Principal, ds, binding string, env domain.IntakeEnvelope) (domain.Record, bool, error) {
	if p.svc != nil {
		list, err := p.svc.ListDatasets(ctx, domain.OfflinePrincipal{})
		if err != nil {
			return domain.Record{}, false, err
		}
		for _, d := range list {
			if d.ID != ds {
				continue
			}
			if b, ok := d.Bindings[binding]; ok {
				normalized, changed := p.normalizeUniqueEmpty(ctx, ds, b.Collection, env.Payload, false)
				if changed {
					if b.HoneypotField != "" {
						if v, present := env.Payload[b.HoneypotField]; present {
							normalized[b.HoneypotField] = v
						}
					}
					env.Payload = normalized
				}
			}
			break
		}
	}
	return p.svc.SubmitIntake(ctx, principal, ds, binding, env)
}

func (p *Panel) normalizeMCPUniqueEmpty(ctx context.Context, body []byte) []byte {
	var call rpcCall
	if json.Unmarshal(body, &call) != nil || call.Method != "tools/call" {
		return body
	}
	var key string
	var patch bool
	switch call.Params.Name {
	case "records.create":
		key = "data"
	case "records.patch", "records.update":
		key = "data"
		patch = true
	default:
		return body
	}
	ds, _ := call.Params.Arguments["datasetId"].(string)
	collection, _ := call.Params.Arguments["collection"].(string)
	if ds == "" || collection == "" {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var raw map[string]any
	if dec.Decode(&raw) != nil {
		return body
	}
	params, _ := raw["params"].(map[string]any)
	args, _ := params["arguments"].(map[string]any)
	data, _ := args[key].(map[string]any)
	if data == nil {
		return body
	}
	normalized, changed := p.normalizeUniqueEmpty(ctx, ds, collection, data, patch)
	if !changed {
		return body
	}
	args[key] = normalized
	out, err := json.Marshal(raw)
	if err != nil {
		return body
	}
	return out
}
