package panel

import (
	"context"
	"regexp"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

var currencyCode = regexp.MustCompile("^[A-Z]{3}$")

// temporalResource refines inferred date fields from the values of the returned records.
func temporalResource(res schema.Resource, rows []Row) schema.Resource {
	data := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		data = append(data, r.Data)
	}
	return schema.RefineTemporal(res, data)
}

// currencyTotals groups money sums by currency code. It returns nothing for non-money fields.
func currencyTotals(res schema.Resource, rows []Row) map[string]map[string]float64 {
	out := map[string]map[string]float64{}
	for _, f := range res.Fields {
		if f.Column != "money" {
			continue
		}
		groups := map[string]float64{}
		for _, row := range rows {
			v, ok := num(row.Data[f.Name])
			if !ok {
				continue
			}
			cur := str(row.Data["currency"])
			if !currencyCode.MatchString(cur) {
				cur = ""
			}
			groups[cur] += v
		}
		out[f.Name] = groups
	}
	return out
}

// recordLabel returns the display label of a record, following a related title field.
func recordLabel(res schema.Resource, row Row) string {
	data := row.Data
	if l, ok := data[res.TitleField+"__label"]; ok && str(l) != "" {
		return str(l)
	}
	if l := str(data[res.TitleField]); l != "" {
		return l
	}
	return row.ID
}

func (p *Panel) resolvedLabelRows(ctx context.Context, s meta.Session, res schema.Resource, rows []Row) {
	if f, ok := res.Field(res.TitleField); ok && f.Target != "" {
		p.resolveRelations(ctx, s, res, rows)
	}
}
