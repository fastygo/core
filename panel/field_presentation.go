package panel

import "github.com/fastygo/core/schema"

// FieldDisplayHint describes how one field is displayed and filtered.
type FieldDisplayHint struct {
	// Display selects the renderer. Currently "badge" is supported; empty keeps the inferred renderer.
	Display string
	// Filterable adds the field to the list filters.
	Filterable bool
}

// FieldPresentation registers display hints for a collection, alongside FieldPolicy.
// It changes presentation only and does not affect writes.
type FieldPresentation struct {
	// Dataset limits the hints to one dataset; empty matches every dataset.
	Dataset string
	// Collection limits the hints to one collection; empty matches every collection.
	Collection string
	// Fields maps field names to display hints.
	Fields map[string]FieldDisplayHint
	// FilterOrder lists filter fields that appear first, in the given order.
	// Filters not listed follow in schema order. When empty, every filter keeps schema order.
	FilterOrder []string
}

// AddFieldPresentation registers display hints. Call it before serving requests.
func (p *Panel) AddFieldPresentation(fp FieldPresentation) {
	p.presentations = append(p.presentations, fp)
}

func (p *Panel) applyFieldPresentations(res schema.Resource) schema.Resource {
	var fields []schema.Field
	for _, fp := range p.presentations {
		if (fp.Dataset != "" && fp.Dataset != res.Dataset) || (fp.Collection != "" && fp.Collection != res.Collection) {
			continue
		}
		for i, f := range res.Fields {
			h, ok := fp.Fields[f.Name]
			order := -1
			for j, name := range fp.FilterOrder {
				if name == f.Name {
					order = j
					break
				}
			}
			if !ok && order < 0 {
				continue
			}
			if fields == nil {
				fields = append([]schema.Field(nil), res.Fields...)
			}
			if h.Display == "badge" {
				fields[i].Column = "badge"
			}
			if h.Filterable {
				fields[i].Filterable = true
			}
			if order >= 0 {
				n := order
				fields[i].FilterOrder = &n
			}
		}
	}
	if fields != nil {
		res.Fields = fields
	}
	return res
}
