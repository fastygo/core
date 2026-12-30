package panel

import (
	"context"
	"net/http"
	"strings"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

// resolveRelations adds "<field>__label" for belongsTo and manyToMany values.
func (p *Panel) resolveRelations(ctx context.Context, s meta.Session, res schema.Resource, rows []Row) {
	p.resolveRelationsDepth(ctx, s, res, rows, 0)
}

func (p *Panel) resolveRelationsDepth(ctx context.Context, s meta.Session, res schema.Resource, rows []Row, depth int) {
	if len(rows) == 0 || depth > 3 {
		return
	}
	cache := map[string]map[string]string{}
	labels := func(target string) map[string]string {
		if m, ok := cache[target]; ok {
			return m
		}
		m := map[string]string{}
		if tr, err := p.Resource(ctx, res.Dataset, target); err == nil && p.Can(ctx, s.Role, tr.Key(), "read") {
			if recs, err := p.svc.ListRecords(ctx, p.Principal(ctx, s), res.Dataset, target); err == nil {
				targets := make([]Row, 0, len(recs))
				for _, rec := range recs {
					if !recordInTenant(ctx, tr, rec.Data) {
						continue
					}
					targets = append(targets, rowOf(rec))
				}
				// A related record may itself be titled by a relation (for example a child record titled by its parent).
				if tf, ok := tr.Field(tr.TitleField); ok && tf.Target != "" && tf.Target != target {
					p.resolveRelationsDepth(ctx, s, tr, targets, depth+1)
				}
				for _, rec := range targets {
					m[rec.ID] = recordLabel(tr, rec)
				}
			}
		}
		cache[target] = m
		return m
	}
	for i := range rows {
		for _, f := range res.Fields {
			if f.Target == "" {
				continue
			}
			m := labels(f.Target)
			v := rows[i].Data[f.Name]
			if list, ok := v.([]any); ok {
				out := make([]string, 0, len(list))
				for _, e := range list {
					if l, ok := m[str(e)]; ok {
						out = append(out, l)
					} else {
						out = append(out, str(e))
					}
				}
				rows[i].Data[f.Name+"__label"] = out
			} else if v != nil && str(v) != "" {
				if l, ok := m[str(v)]; ok {
					rows[i].Data[f.Name+"__label"] = l
				}
			}
		}
	}
}

// handleOptions lists picker options of a resource for belongsTo / manyToMany controls.
func (p *Panel) handleOptions(w http.ResponseWriter, r *http.Request, s meta.Session) {
	res, ok := p.guard(w, r, s, "read")
	if !ok {
		return
	}
	recs, err := p.svc.ListRecords(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection)
	if err != nil {
		coreErr(w, err)
		return
	}
	q := strings.ToLower(r.URL.Query().Get("q"))
	out := []map[string]string{}
	optionRows := make([]Row, 0, len(recs))
	for _, rec := range recs {
		if !recordInTenant(r.Context(), res, rec.Data) {
			continue
		}
		optionRows = append(optionRows, rowOf(rec))
	}
	p.resolvedLabelRows(r.Context(), s, res, optionRows)
	for _, rec := range optionRows {
		label := recordLabel(res, rec)
		if q != "" && !strings.Contains(strings.ToLower(label), q) {
			continue
		}
		out = append(out, map[string]string{"id": rec.ID, "label": label})
		if len(out) >= 50 {
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": out})
}
