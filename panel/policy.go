package panel

import "github.com/fastygo/core/schema"

// FieldPolicy marks collections or fields as read-only or process-managed.
// Core derives resources from Entity v3 without domain rules; a module registers its own
// policies, for example a domain module marks the fields owned by its workflow
// through its WorkflowProfile. Writes to read-only fields are ignored by the panel, and
// read-only resources reject creates, updates, deletes and imports.
type FieldPolicy struct {
	// Dataset limits the policy to one dataset; empty matches every dataset.
	Dataset string
	// Collection limits the policy to one collection; empty matches every collection.
	Collection string
	// Fields lists the fields to mark read-only. Empty marks the whole collection read-only.
	Fields []string
}

// AddFieldPolicy registers a read-only policy. Call it before serving requests.
func (p *Panel) AddFieldPolicy(fp FieldPolicy) {
	p.policies = append(p.policies, fp)
}

func (fp FieldPolicy) matches(r schema.Resource) bool {
	return (fp.Dataset == "" || fp.Dataset == r.Dataset) && (fp.Collection == "" || fp.Collection == r.Collection)
}

// applyFieldPolicies returns res with the registered read-only policies applied.
func (p *Panel) applyFieldPolicies(res schema.Resource) schema.Resource {
	var fields []schema.Field
	for _, fp := range p.policies {
		if !fp.matches(res) {
			continue
		}
		if len(fp.Fields) == 0 {
			res.Readonly = true
			if fields == nil {
				fields = append([]schema.Field(nil), res.Fields...)
			}
			for i := range fields {
				fields[i].Readonly = true
			}
			continue
		}
		for i, f := range res.Fields {
			for _, name := range fp.Fields {
				if f.Name != name {
					continue
				}
				if fields == nil {
					fields = append([]schema.Field(nil), res.Fields...)
				}
				fields[i].Readonly = true
			}
		}
	}
	if fields != nil {
		res.Fields = fields
	}
	return res
}
