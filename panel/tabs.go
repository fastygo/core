package panel

import (
	"context"
	"strings"

	"github.com/fastygo/core/schema"
)

// TabCondition filters rows for a custom list tab.
type TabCondition struct {
	Field string `json:"field"`
	Op    string `json:"op"` // "eq", "neq", "null", "notNull", "ge", "le", "lt", "gt"
	Value any    `json:"value,omitempty"`
}

// Tab is a named list tab with one or more conditions that must all hold.
type Tab struct {
	Name       string         `json:"name"`
	Label      string         `json:"label"`
	Conditions []TabCondition `json:"conditions"`
}

// NewTab creates a custom list tab.
func NewTab(name, label string) Tab {
	if label == "" {
		label = name
	}
	return Tab{Name: name, Label: label}
}

func (t Tab) Where(field string, value any) Tab {
	t.Conditions = append(append([]TabCondition(nil), t.Conditions...), TabCondition{Field: field, Op: "eq", Value: value})
	return t
}

func (t Tab) WhereNot(field string, value any) Tab {
	t.Conditions = append(append([]TabCondition(nil), t.Conditions...), TabCondition{Field: field, Op: "neq", Value: value})
	return t
}

func (t Tab) WhereNull(field string) Tab {
	t.Conditions = append(append([]TabCondition(nil), t.Conditions...), TabCondition{Field: field, Op: "null"})
	return t
}

func (t Tab) WhereNotNull(field string) Tab {
	t.Conditions = append(append([]TabCondition(nil), t.Conditions...), TabCondition{Field: field, Op: "notNull"})
	return t
}

func (t Tab) WhereGe(field string, value any) Tab {
	t.Conditions = append(append([]TabCondition(nil), t.Conditions...), TabCondition{Field: field, Op: "ge", Value: value})
	return t
}

func (t Tab) WhereLe(field string, value any) Tab {
	t.Conditions = append(append([]TabCondition(nil), t.Conditions...), TabCondition{Field: field, Op: "le", Value: value})
	return t
}

func (t Tab) WhereLt(field string, value any) Tab {
	t.Conditions = append(append([]TabCondition(nil), t.Conditions...), TabCondition{Field: field, Op: "lt", Value: value})
	return t
}

func (t Tab) WhereGt(field string, value any) Tab {
	t.Conditions = append(append([]TabCondition(nil), t.Conditions...), TabCondition{Field: field, Op: "gt", Value: value})
	return t
}

type resourceTab struct {
	dataset    string
	collection string
	tab        Tab
}

// AddTab registers a custom list tab for a resource. Empty dataset matches every dataset with that collection.
func (p *Panel) AddTab(dataset, collection string, tab Tab) {
	if tab.Name == "" || collection == "" {
		return
	}
	if tab.Label == "" {
		tab.Label = tab.Name
	}
	p.mu.Lock()
	p.tabs = append(p.tabs, resourceTab{dataset: dataset, collection: collection, tab: tab})
	p.mu.Unlock()
}

// AddTabs registers several custom list tabs for a resource.
func (p *Panel) AddTabs(dataset, collection string, tabs ...Tab) {
	for _, t := range tabs {
		p.AddTab(dataset, collection, t)
	}
}

func (p *Panel) visibleTabs(ctx context.Context, role string, res schema.Resource) []Tab {
	p.mu.Lock()
	all := append([]resourceTab(nil), p.tabs...)
	p.mu.Unlock()
	canPII := p.Can(ctx, role, res.Key(), "pii")
	var out []Tab
	for _, rt := range all {
		if (rt.dataset != "" && rt.dataset != res.Dataset) || rt.collection != res.Collection {
			continue
		}
		hidden := false
		for _, c := range rt.tab.Conditions {
			if f, ok := res.Field(c.Field); ok && f.PII && !canPII {
				hidden = true
				break
			}
		}
		if !hidden {
			out = append(out, rt.tab)
		}
	}
	return out
}

func isNullish(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s) == ""
	}
	return false
}

func matchesTab(row Row, tab Tab) bool {
	for _, c := range tab.Conditions {
		v := fieldValue(row, c.Field)
		switch c.Op {
		case "eq", "":
			if isNullish(v) || str(v) != str(c.Value) {
				return false
			}
		case "neq":
			if !isNullish(v) && str(v) == str(c.Value) {
				return false
			}
		case "null":
			if !isNullish(v) {
				return false
			}
		case "notNull":
			if isNullish(v) {
				return false
			}
		case "ge":
			if isNullish(v) || compare(v, c.Value) < 0 {
				return false
			}
		case "le":
			if isNullish(v) || compare(v, c.Value) > 0 {
				return false
			}
		case "lt":
			if isNullish(v) || compare(v, c.Value) >= 0 {
				return false
			}
		case "gt":
			if isNullish(v) || compare(v, c.Value) <= 0 {
				return false
			}
		}
	}
	return true
}

func findCustomTab(tabs []Tab, name string) (Tab, bool) {
	for _, t := range tabs {
		if t.Name == name {
			return t, true
		}
	}
	return Tab{}, false
}

func buildCustomTabs(tabs []Tab, rows []Row, includeCounts bool) []map[string]any {
	out := make([]map[string]any, 0, len(tabs)+1)
	all := map[string]any{"value": ""}
	if includeCounts {
		all["count"] = len(rows)
	}
	out = append(out, all)
	for _, t := range tabs {
		entry := map[string]any{"value": t.Name, "label": t.Label}
		if includeCounts {
			n := 0
			for _, row := range rows {
				if matchesTab(row, t) {
					n++
				}
			}
			entry["count"] = n
		}
		out = append(out, entry)
	}
	return out
}
