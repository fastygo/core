// Package schema turns Entity v3 models into the resource descriptions the panel renders:
// columns, form controls, filters and relation targets, derived at runtime from the schema.
package schema

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/fastygo/server/pkg/entity"
)

// FieldCondition hides a field unless another field matches.
type FieldCondition struct {
	Field     string `json:"field"`
	Equals    any    `json:"equals,omitempty"`
	NotEquals any    `json:"notEquals,omitempty"`
}

// RepeaterField describes one sub-field inside a repeater item.
type RepeaterField struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Type    string   `json:"type,omitempty"`
	Options []string `json:"options,omitempty"`
}

// ActionField describes one input in a custom action modal form.
type ActionField struct {
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	Type     string   `json:"type,omitempty"`
	Required bool     `json:"required,omitempty"`
	Readonly bool     `json:"readonly,omitempty"`
	Default  any      `json:"default,omitempty"`
	Options  []string `json:"options,omitempty"`
}

// ResourceAction describes a custom row, header or bulk action exposed to the UI.
type ResourceAction struct {
	Name       string              `json:"name"`
	Label      string              `json:"label"`
	Scope      string              `json:"scope"` // "row", "header", or "bulk"
	AlsoRow    bool                `json:"alsoRow,omitempty"`
	Tone       string              `json:"tone,omitempty"`
	Confirm    string              `json:"confirm,omitempty"`
	Fields     []ActionField       `json:"fields,omitempty"`
	When       map[string][]string `json:"when,omitempty"`
	WhenNot    map[string][]string `json:"whenNot,omitempty"`
	FromRecord bool                `json:"fromRecord,omitempty"`
	InTrash    bool                `json:"inTrash,omitempty"`
}

// FormSection groups fields into a section, tab or wizard step.
type FormSection struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Fields      []string `json:"fields,omitempty"`
}

// Field is one field as the panel shows it.
type Field struct {
	Name         string   `json:"name"`
	Label        string   `json:"label"`
	Type         string   `json:"type"`
	Control      string   `json:"control"`
	Column       string   `json:"column"`
	Required     bool     `json:"required"`
	PII          bool     `json:"pii"`
	Nullable     bool     `json:"-"`
	HasDefault   bool     `json:"hasDefault,omitempty"`
	DefaultValue any      `json:"default,omitempty"`
	Private      bool     `json:"private,omitempty"`
	Options      []string `json:"options,omitempty"`
	Target       string   `json:"target,omitempty"`
	Sortable     bool     `json:"sortable"`
	Readonly     bool     `json:"readonly,omitempty"`
	// Filterable and FilterOrder are display hints registered by modules.
	Filterable  bool `json:"filterable,omitempty"`
	FilterOrder *int `json:"filterOrder,omitempty"`
	// FilterChoices lists the values offered by the field's list filter, when known.
	FilterChoices []string `json:"filterChoices,omitempty"`
	// Format is a formatting hint for clients: "date", "datetime" or "money".
	Format string `json:"format,omitempty"`
	// CurrencyField names the sibling field holding the ISO 4217 currency for money fields.
	CurrencyField string `json:"currencyField,omitempty"`
	// Section groups the field into a named form section or tab.
	Section string `json:"section,omitempty"`
	// Step places the field on a 1-based wizard step.
	Step int `json:"step,omitempty"`
	// VisibleWhen shows the field only when another field matches.
	VisibleWhen *FieldCondition `json:"visibleWhen,omitempty"`
	// RepeaterFields lists the sub-fields for a repeater control.
	RepeaterFields []RepeaterField `json:"repeaterFields,omitempty"`
	// Translatable marks a field whose value is a map of locale code to translated text.
	Translatable bool `json:"translatable,omitempty"`
	// AttributeSets describes typed inputs stored inside this json field.
	AttributeSets     []AttributeSet `json:"attributeSets,omitempty"`
	AttributeSetField string         `json:"attributeSetField,omitempty"`
	// temporalFixed is set when the schema declares the date or datetime presentation explicitly.
	temporalFixed bool
}

// Resource is one collection as a panel resource.
type Resource struct {
	Dataset      string           `json:"dataset"`
	Collection   string           `json:"collection"`
	Label        string           `json:"label"`
	Singular     string           `json:"singular"`
	Icon         string           `json:"icon"`
	TitleField   string           `json:"titleField"`
	TabField     string           `json:"tabField,omitempty"`
	Fields       []Field          `json:"fields"`
	Readonly     bool             `json:"readonly,omitempty"`
	FormLayout   string           `json:"formLayout,omitempty"`
	FormSections []FormSection    `json:"formSections,omitempty"`
	Actions      []ResourceAction `json:"actions,omitempty"`
	// Strict is true for Entity v3 collections that declare idStrategy.
	Strict bool `json:"-"`
	// TenantField is set by the panel when Tenancy.Column splits this resource.
	TenantField string `json:"-"`
}

// Key is "dataset/collection".
func (r Resource) Key() string { return r.Dataset + "/" + r.Collection }

// Field returns a field by name.
func (r Resource) Field(name string) (Field, bool) {
	for _, f := range r.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

// Control maps an Entity v3 field type to a form control.
func Control(fieldType string) string {
	switch fieldType {
	case "text":
		return "textarea"
	case "email":
		return "email"
	case "url":
		return "url"
	case "boolean":
		return "toggle"
	case "integer", "number":
		return "number"
	case "money":
		return "money"
	case "decimal":
		return "decimal"
	case "date":
		return "date"
	case "datetime", "timestamp":
		return "datetime"
	case "enum":
		return "select"
	case "belongsTo", "relation":
		return "belongsTo"
	case "manyToMany":
		return "manyToMany"
	case "json":
		return "json"
	default:
		return "text"
	}
}

// Column maps an Entity v3 field type to a list cell renderer.
func Column(fieldType string) string {
	switch fieldType {
	case "boolean":
		return "toggle"
	case "enum":
		return "badge"
	case "money":
		return "money"
	case "date", "datetime", "timestamp":
		return "date"
	case "belongsTo", "relation":
		return "belongsTo"
	case "manyToMany":
		return "manyToMany"
	case "integer", "number", "decimal":
		return "number"
	default:
		return "text"
	}
}

// Label turns "lastActivityAt" or "audit_log" into "Last activity at" / "Audit log".
func Label(name string) string {
	var b strings.Builder
	prevLower := false
	for i, r := range name {
		switch {
		case r == '_' || r == '-':
			b.WriteByte(' ')
			prevLower = false
		case unicode.IsUpper(r) && prevLower:
			b.WriteByte(' ')
			b.WriteRune(unicode.ToLower(r))
			prevLower = false
		case i == 0:
			b.WriteRune(unicode.ToUpper(r))
			prevLower = unicode.IsLower(r) || unicode.IsDigit(r)
		default:
			b.WriteRune(r)
			prevLower = unicode.IsLower(r) || unicode.IsDigit(r)
		}
	}
	return b.String()
}

func hasIDSuffix(name string) bool {
	for _, suf := range []string{"Id", "ID", "_id"} {
		if strings.HasSuffix(name, suf) && len(name) > len(suf) {
			return true
		}
	}
	return false
}

func plural(s string) []string {
	out := []string{s, s + "s", s + "es"}
	if strings.HasSuffix(s, "y") {
		out = append(out, strings.TrimSuffix(s, "y")+"ies")
	}
	return out
}

// relationTarget guesses the collection a belongsTo/manyToMany field points at from its name:
// "contactId" -> "contacts", "itemIds" -> "items", "owner" -> a collection named owner(s).
func relationTarget(field string, collections []string) string {
	base := field
	for _, suf := range []string{"Ids", "IDs", "_ids", "Id", "ID", "_id"} {
		if strings.HasSuffix(base, suf) && len(base) > len(suf) {
			base = strings.TrimSuffix(base, suf)
			break
		}
	}
	cands := plural(base)
	cands = append(cands, plural(strings.ToLower(base))...)
	for _, c := range cands {
		for _, col := range collections {
			if strings.EqualFold(c, col) {
				return col
			}
		}
	}
	return ""
}

// Resources derives the resources of one dataset from its Entity v3 model JSON.
func Resources(dataset string, raw json.RawMessage) ([]Resource, error) {
	var m entity.Model
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	// Entity v3 may carry optional format or default metadata; read it without changing the core model.
	var hints struct {
		Collections []struct {
			IDStrategy string                       `json:"idStrategy"`
			Icon       string                       `json:"icon"`
			Fields     []map[string]json.RawMessage `json:"fields"`
		} `json:"collections"`
	}
	_ = json.Unmarshal(raw, &hints)
	hintFor := func(ci, fi int) temporalHint {
		var h temporalHint
		if ci < len(hints.Collections) && fi < len(hints.Collections[ci].Fields) {
			f := hints.Collections[ci].Fields[fi]
			_ = json.Unmarshal(f["format"], &h.format)
			_ = json.Unmarshal(f["default"], &h.value)
		}
		return h
	}
	names := make([]string, 0, len(m.Collections))
	for _, c := range m.Collections {
		names = append(names, c.Name)
	}
	out := make([]Resource, 0, len(m.Collections))
	for ci, c := range m.Collections {
		icon := "database"
		if ci < len(hints.Collections) && strings.TrimSpace(hints.Collections[ci].Icon) != "" {
			icon = strings.TrimSpace(hints.Collections[ci].Icon)
		}
		r := Resource{
			Dataset:    dataset,
			Collection: c.Name,
			Label:      Label(c.Name),
			Singular:   strings.TrimSuffix(Label(c.Name), "s"),
			Icon:       icon,
		}
		for fi, f := range c.Fields {
			fd := Field{
				Name:     f.Name,
				Label:    Label(f.Name),
				Type:     f.Type,
				Control:  Control(f.Type),
				Column:   Column(f.Type),
				Required: f.Required,
				PII:      f.IsPII(),
				Options:  f.EnumValues(),
				Sortable: f.Type != "manyToMany" && f.Type != "json",
			}
			if f.Type == "belongsTo" || f.Type == "manyToMany" || f.Type == "relation" {
				fd.Target = relationTarget(f.Name, names)
			} else if f.Type == "string" && hasIDSuffix(f.Name) {
				// Some schemas store references as plain strings named <collection>Id.
				if t := relationTarget(f.Name, names); t != "" && t != c.Name {
					fd.Target = t
					fd.Control, fd.Column = "belongsTo", "belongsTo"
				}
			}
			inferPresentation(&fd, c.Fields, hintFor(ci, fi))
			if ci < len(hints.Collections) && hints.Collections[ci].IDStrategy != "" && fi < len(hints.Collections[ci].Fields) {
				h := hints.Collections[ci].Fields[fi]
				_ = json.Unmarshal(h["nullable"], &fd.Nullable)
				if d, ok := h["default"]; ok {
					fd.HasDefault = true
					if !fd.PII {
						dec := json.NewDecoder(strings.NewReader(string(d)))
						dec.UseNumber()
						_ = dec.Decode(&fd.DefaultValue)
					}
				}
				if f.Target != "" && (f.Type == "belongsTo" || f.Type == "manyToMany" || f.Type == "relation") {
					fd.Target = f.Target
				}
				if f.Type == "datetime" || f.Type == "timestamp" {
					fd.Control, fd.Column = "datetime", "datetime"
				}
			}
			r.Fields = append(r.Fields, fd)
		}
		if ci < len(hints.Collections) {
			r.Strict = hints.Collections[ci].IDStrategy != ""
		}
		attachAttributeSets(&r, c)
		r.TitleField = titleField(r.Fields)
		r.TabField = tabField(c.Name, r.Fields)
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Collection < out[j].Collection })
	return out, nil
}

func titleField(fields []Field) string {
	for _, want := range []string{"title", "name", "subject", "label"} {
		for _, f := range fields {
			if f.Name == want {
				return f.Name
			}
		}
	}
	for _, f := range fields {
		if f.Type == "string" {
			return f.Name
		}
	}
	return ""
}

// tabField picks the field whose values become list tabs: "status" first, else the first enum.
func tabField(collection string, fields []Field) string {
	for _, want := range []string{"status", "kind", "state"} {
		for _, f := range fields {
			if f.Name == want && (f.Type == "string" || f.Type == "enum") {
				return f.Name
			}
		}
	}
	for _, f := range fields {
		if f.Type == "enum" {
			return f.Name
		}
	}
	_ = collection
	return ""
}

type temporalHint struct {
	format string
	value  string
}

// IsDateOnly reports whether v is a calendar date without a time (YYYY-MM-DD).
func IsDateOnly(v string) bool {
	if len(v) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", v)
	return err == nil
}

func dateOnlyName(name string) bool {
	n := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(name, "_", ""), "-", ""))
	switch n {
	case "date", "dueat", "birthday", "birthdate":
		return true
	}
	return strings.HasSuffix(name, "Date") || strings.HasSuffix(name, "_date") ||
		(strings.HasSuffix(name, "On") && len(name) > 2) || strings.HasSuffix(name, "_on")
}

// RefineTemporal adjusts inferred string date fields to the shape of stored values.
// Explicit schema types and formats are left unchanged.
func RefineTemporal(r Resource, rows []map[string]any) Resource {
	var fields []Field
	for i, f := range r.Fields {
		if f.Type != "string" || f.temporalFixed || f.Target != "" || (f.Control != "datetime" && f.Control != "date") {
			continue
		}
		dates, times := 0, 0
		for _, row := range rows {
			v, ok := row[f.Name].(string)
			if !ok || v == "" {
				continue
			}
			if IsDateOnly(v) {
				dates++
			} else if len(v) > 10 && IsDateOnly(v[:10]) && (v[10] == 'T' || v[10] == ' ') {
				times++
			}
		}
		want := f.Control
		if dates > 0 && times == 0 {
			want = "date"
		} else if times > 0 && dates == 0 {
			want = "datetime"
		}
		if want != f.Control {
			if fields == nil {
				fields = append([]Field(nil), r.Fields...)
			}
			fields[i].Control, fields[i].Column = want, want
		}
	}
	if fields != nil {
		r.Fields = fields
	}
	return r
}

// inferPresentation refines controls for schemas that store dates, categories and
// amounts as plain strings or numbers: *At strings become datetime, category names become
// badges, and "amount" becomes money when the collection also has a currency field.
func inferPresentation(fd *Field, siblings []entity.Field, hints ...temporalHint) {
	if fd.Target != "" {
		return
	}
	if fd.Type == "datetime" || fd.Type == "timestamp" {
		fd.Column = "datetime"
		fd.temporalFixed = true
		return
	}
	if fd.Type == "date" {
		fd.temporalFixed = true
		return
	}
	if fd.Type == "string" {
		var h temporalHint
		if len(hints) > 0 {
			h = hints[0]
		}
		switch h.format {
		case "date":
			fd.Control, fd.Column = "date", "date"
			fd.temporalFixed = true
			return
		case "date-time", "datetime":
			fd.Control, fd.Column = "datetime", "datetime"
			fd.temporalFixed = true
			return
		}
		isAt := (strings.HasSuffix(fd.Name, "At") && len(fd.Name) > 2) || strings.HasSuffix(fd.Name, "_at")
		if isAt || dateOnlyName(fd.Name) {
			kind := "datetime"
			if IsDateOnly(h.value) {
				kind = "date"
			} else if len(h.value) > 10 && IsDateOnly(h.value[:10]) {
				kind = "datetime"
			} else if dateOnlyName(fd.Name) {
				kind = "date"
			}
			fd.Control, fd.Column = kind, kind
			return
		}
	}
	if fd.Type == "string" && len(fd.Options) == 0 {
		switch fd.Name {
		case "kind", "status", "state", "type":
			fd.Column = "badge"
		}
	}
	if fd.Name == "amount" && (fd.Type == "number" || fd.Type == "integer" || fd.Type == "decimal") {
		for _, o := range siblings {
			if o.Name == "currency" {
				fd.Column = "money"
			}
		}
	}
}
