package panel

import (
	"strings"

	"github.com/fastygo/core/schema"
)

// FieldDisplayHint describes how one field is displayed and filtered.
type FieldDisplayHint struct {
	// Display selects the renderer. "badge" and "media" (attachment) are supported; empty keeps the inferred renderer.
	Display string
	// Filterable adds the field to the list filters.
	Filterable bool
	// FilterChoices lists the values offered by the field's list filter.
	// When empty, the schema enum values are used.
	FilterChoices []string
	// Format overrides the formatting hint ("date", "datetime" or "money").
	// When empty, the hint is inferred from the field type and control.
	Format         string
	Section        string
	Step           int
	VisibleWhen    *schema.FieldCondition
	RepeaterFields []schema.RepeaterField
	Translatable   bool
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
	FilterOrder  []string
	FormLayout   string
	FormSections []schema.FormSection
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
			switch h.Display {
			case "media":
				fields[i].Control, fields[i].Column = "media", "media"
			case "gallery":
				fields[i].Control, fields[i].Column = "gallery", "gallery"
			case "markdown":
				fields[i].Control, fields[i].Column = "markdown", "markdown"
			case "repeater":
				fields[i].Control, fields[i].Column = "repeater", "repeater"
			}
			if h.Section != "" {
				fields[i].Section = h.Section
			}
			if h.Step > 0 {
				fields[i].Step = h.Step
			}
			if h.VisibleWhen != nil {
				fields[i].VisibleWhen = h.VisibleWhen
			}
			if len(h.RepeaterFields) > 0 {
				fields[i].RepeaterFields = append([]schema.RepeaterField(nil), h.RepeaterFields...)
			}
			if h.Translatable {
				fields[i].Translatable = true
			}
			if h.Filterable {
				fields[i].Filterable = true
			}
			if order >= 0 {
				n := order
				fields[i].FilterOrder = &n
			}
		}
		if fp.FormLayout != "" {
			res.FormLayout = fp.FormLayout
		}
		if len(fp.FormSections) > 0 {
			res.FormSections = append([]schema.FormSection(nil), fp.FormSections...)
		}
	}
	if fields != nil {
		res.Fields = fields
	}
	return res
}

// applyPresentationMetadata fills filter choices and formatting hints on resource fields.
// It extends FieldPresentation and only adds metadata; rendering is unchanged.
func (p *Panel) applyPresentationMetadata(res schema.Resource) schema.Resource {
	fields := append([]schema.Field(nil), res.Fields...)
	for i := range fields {
		f := &fields[i]
		switch {
		case f.Type == "money" || f.Column == "money":
			f.Format = "money"
		case f.Control == "datetime" || f.Column == "datetime":
			f.Format = "datetime"
		case f.Control == "date" || f.Column == "date" || f.Type == "date":
			f.Format = "date"
		}
		if f.Format == "money" {
			for _, o := range fields {
				if o.Name == "currency" || strings.EqualFold(o.Name, f.Name+"Currency") {
					f.CurrencyField = o.Name
					break
				}
			}
		}
		if len(f.Options) > 0 && (f.Filterable || f.Control == "enum" || f.Name == res.TabField) {
			f.FilterChoices = append([]string(nil), f.Options...)
		}
		for _, fp := range p.presentations {
			if (fp.Dataset != "" && fp.Dataset != res.Dataset) || (fp.Collection != "" && fp.Collection != res.Collection) {
				continue
			}
			h, ok := fp.Fields[f.Name]
			if !ok {
				continue
			}
			if len(h.FilterChoices) > 0 {
				f.FilterChoices = append([]string(nil), h.FilterChoices...)
			}
			if h.Format != "" {
				f.Format = h.Format
			}
		}
	}
	res.Fields = fields
	return res
}
