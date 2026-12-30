package panel

import (
	"context"

	"github.com/fastygo/core/meta"

	"github.com/fastygo/core/schema"
)

// treeParentField returns the self-referencing parent field of a taxonomy collection.
// A field qualifies when it is named "parent" or "parentId", or when it is a relation
// whose target is the collection itself.
func treeParentField(res schema.Resource) string {
	for _, f := range res.Fields {
		if f.Name == "parent" || f.Name == "parentId" {
			return f.Name
		}
		if f.Target != "" && f.Target == res.Collection && (f.Control == "belongsTo" || f.Column == "belongsTo") {
			return f.Name
		}
	}
	return ""
}

// checkTreeParent rejects a parent that is the record itself or that would create an indirect cycle.
// id is empty when a new record has no client-supplied id.
func (p *Panel) checkTreeParent(ctx context.Context, s meta.Session, res schema.Resource, id string, data map[string]any) map[string]string {
	field := treeParentField(res)
	if field == "" {
		return nil
	}
	parent, _ := data[field].(string)
	if parent == "" {
		return nil
	}
	if id != "" && parent == id {
		return map[string]string{field: "cycle"}
	}
	if id == "" {
		return nil
	}
	recs, err := p.svc.ListRecords(ctx, p.Principal(ctx, s), res.Dataset, res.Collection)
	if err != nil {
		return nil
	}
	parents := map[string]string{}
	for _, rec := range recs {
		if v, ok := rec.Data[field].(string); ok {
			parents[rec.ID] = v
		}
	}
	seen := map[string]bool{}
	for cur := parent; cur != ""; cur = parents[cur] {
		if cur == id {
			return map[string]string{field: "cycle"}
		}
		if seen[cur] {
			break
		}
		seen[cur] = true
	}
	return nil
}
