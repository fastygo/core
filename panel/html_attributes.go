package panel

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/fastygo/core/schema"
)

func attributeSet(f schema.Field, selected string) *schema.AttributeSet {
	if len(f.AttributeSets) == 0 {
		return nil
	}
	if f.AttributeSetField == "" {
		return &f.AttributeSets[0]
	}
	for i := range f.AttributeSets {
		if f.AttributeSets[i].Name == selected {
			return &f.AttributeSets[i]
		}
	}
	return nil
}

func attributeValues(v any) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		return x
	}
	return map[string]any{}
}

// htmlAttributeFields renders the typed inputs of every attribute set. Without JavaScript the
// sets are all visible; on submission only the selected set is read.
func htmlAttributeFields(f schema.Field, values map[string]any, errs map[string]string) []htmlFormField {
	data := attributeValues(values[f.Name])
	var out []htmlFormField
	seen := map[string]bool{}
	multiple := f.AttributeSetField != ""
	for _, set := range f.AttributeSets {
		for _, a := range set.Attributes {
			if seen[a.Name] {
				continue
			}
			seen[a.Name] = true
			name := f.Name + "." + a.Name
			label := a.Label
			if multiple {
				// Attributes are identical in type across sets; list the sets that use this one.
				var titles []string
				for _, other := range f.AttributeSets {
					for _, b := range other.Attributes {
						if b.Name == a.Name {
							title := other.Title
							if title == "" {
								title = other.Name
							}
							titles = append(titles, title)
						}
					}
				}
				label += " (" + strings.Join(titles, ", ") + ")"
			}
			if a.Type == "money" && a.Currency != "" {
				label += " (" + a.Currency + ")"
			}
			v, present := data[a.Name]
			if !present {
				v = a.Default
			}
			typ := "text"
			options := a.Options
			switch a.Type {
			case "text":
				typ = "textarea"
			case "integer", "money":
				typ = "number"
			case "date":
				typ = "date"
			case "datetime":
				typ = "datetime-local"
			case "boolean":
				typ = "attribute-boolean"
			}
			value := ""
			if v != nil {
				value = str(v)
				if value == "" {
					// Keep unusual stored values visible; the server validates them.
					if _, ok := v.(string); !ok {
						value = cellText(v)
					}
				}
			}
			out = append(out, htmlFormField{
				Name: name, Label: label, Type: typ, Value: value,
				Required: a.Required && !multiple, Error: errs[name],
				Options: options, Readonly: f.Readonly,
			})
		}
	}
	return out
}

// htmlAttributeInput reads typed attribute inputs from an HTML form.
// ok is false for forms that submit the holder as a single JSON value.
func htmlAttributeInput(form url.Values, f schema.Field, selected string, existing map[string]any) (map[string]any, bool) {
	if len(f.AttributeSets) == 0 || form.Get("_attributes."+f.Name) == "" {
		return nil, false
	}
	set := attributeSet(f, selected)
	if set == nil {
		return map[string]any{}, true
	}
	prev := attributeValues(existing[f.Name])
	out := map[string]any{}
	for _, a := range set.Attributes {
		key := f.Name + "." + a.Name
		v := form.Get(key)
		if a.Type != "text" {
			v = strings.TrimSpace(v)
		}
		if v == "" {
			if old, ok := prev[a.Name]; ok && old == nil && a.Nullable {
				out[a.Name] = nil
			}
			continue
		}
		switch a.Type {
		case "integer", "money":
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				out[a.Name] = n
				continue
			}
		case "boolean":
			if b, err := strconv.ParseBool(v); err == nil {
				out[a.Name] = b
				continue
			}
		}
		out[a.Name] = v
	}
	return out, true
}

// preservesNullAttributes keeps an explicitly null attributes object distinct from an absent one.
func preservesNullAttributes(res schema.Resource, key string, raw map[string]any) bool {
	v, present := raw[key]
	if !present {
		return false
	}
	for _, f := range res.Fields {
		if f.Name == key && len(f.AttributeSets) > 0 {
			if v == nil {
				return true
			}
			if s, ok := v.(string); ok && strings.TrimSpace(s) == "null" {
				return true
			}
		}
	}
	return false
}
