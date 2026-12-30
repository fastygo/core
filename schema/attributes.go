package schema

import "github.com/fastygo/server/pkg/entity"

// Attribute is one typed input of an attribute set.
type Attribute struct {
	Name      string   `json:"name"`
	Label     string   `json:"label"`
	Type      string   `json:"type"`
	Required  bool     `json:"required,omitempty"`
	Nullable  bool     `json:"nullable,omitempty"`
	Default   any      `json:"default,omitempty"`
	MinLength *int     `json:"minLength,omitempty"`
	MaxLength *int     `json:"maxLength,omitempty"`
	Minimum   *int64   `json:"minimum,omitempty"`
	Maximum   *int64   `json:"maximum,omitempty"`
	Currency  string   `json:"currency,omitempty"`
	Options   []string `json:"options,omitempty"`
}

// AttributeSet is a named group of typed attributes.
type AttributeSet struct {
	Name       string      `json:"name"`
	Title      string      `json:"title,omitempty"`
	Attributes []Attribute `json:"attributes"`
}

func attachAttributeSets(r *Resource, c entity.Collection) {
	if len(c.AttributeSets) == 0 {
		return
	}
	var sets []AttributeSet
	var names []string
	for _, set := range c.AttributeSets {
		out := AttributeSet{Name: set.Name, Title: set.Title, Attributes: []Attribute{}}
		for _, a := range set.Attributes {
			label := a.Title
			if label == "" {
				label = Label(a.Name)
			}
			options := append([]string(nil), a.Values...)
			if len(options) == 0 {
				for _, o := range a.Options {
					options = append(options, o.Value)
				}
			}
			out.Attributes = append(out.Attributes, Attribute{
				Name: a.Name, Label: label, Type: a.Type, Required: a.Required, Nullable: a.Nullable,
				Default: a.Default, MinLength: a.MinLength, MaxLength: a.MaxLength,
				Minimum: a.Minimum, Maximum: a.Maximum, Currency: a.Currency, Options: options,
			})
		}
		sets = append(sets, out)
		names = append(names, set.Name)
	}
	for i := range r.Fields {
		if r.Fields[i].Name == c.AttributesField {
			r.Fields[i].AttributeSets = sets
			r.Fields[i].AttributeSetField = c.AttributeSetField
		}
		if c.AttributeSetField != "" && r.Fields[i].Name == c.AttributeSetField && r.Fields[i].Control == "text" && len(r.Fields[i].Options) == 0 {
			r.Fields[i].Options = names
		}
	}
}
