package panel

import (
	"net/http"
	"sort"
	"strconv"
)

// Widget is one dashboard widget registered by a module or app.
type Widget struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Type is stat, trend, table or chart.
	Type string `json:"type"`
	// Resource is "dataset/collection". The widget is hidden when the role cannot read it.
	Resource string         `json:"resource"`
	Query    AggregateQuery `json:"query"`
	// Columns lists table columns.
	Columns []string `json:"columns,omitempty"`
	// Limit caps table rows.
	Limit int `json:"limit,omitempty"`
}

// Dashboard is a named set of widgets.
type Dashboard struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Widgets []Widget `json:"widgets"`
}

// AddDashboard registers a dashboard. Widgets are filtered by tenant and RBAC when served.
func (p *Panel) AddDashboard(d Dashboard) {
	p.dashboards = append(p.dashboards, d)
}

func (p *Panel) agg() Aggregator {
	if p.aggregator == nil {
		return scanAggregator{}
	}
	return p.aggregator
}

func splitResource(key string) (string, string) {
	for i := 0; i < len(key); i++ {
		if key[i] == '/' {
			return key[:i], key[i+1:]
		}
	}
	return key, ""
}

func (p *Panel) handleDashboards(w http.ResponseWriter, r *http.Request, s Session) {
	out := []map[string]any{}
	for _, d := range p.dashboards {
		widgets := []Widget{}
		for _, wd := range d.Widgets {
			if p.Can(r.Context(), s.Role, wd.Resource, "read") {
				widgets = append(widgets, wd)
			}
		}
		if len(widgets) > 0 {
			out = append(out, map[string]any{"id": d.ID, "title": d.Title, "widgets": widgets})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"dashboards": out})
}

func (p *Panel) handleDashboardWidget(w http.ResponseWriter, r *http.Request, s Session) {
	id, wid := r.PathValue("id"), r.PathValue("widget")
	for _, d := range p.dashboards {
		if d.ID != id {
			continue
		}
		for _, wd := range d.Widgets {
			if wd.ID != wid {
				continue
			}
			if !p.Can(r.Context(), s.Role, wd.Resource, "read") {
				writeErr(w, http.StatusNotFound, "not_found", "Not found.")
				return
			}
			ds, col := splitResource(wd.Resource)
			if wd.Type == "table" {
				res, err := p.Resource(r.Context(), ds, col)
				if err != nil {
					writeErr(w, http.StatusNotFound, "not_found", "Not found.")
					return
				}
				rows, err := p.queryAllPushed(r.Context(), s, res, nil)
				if err != nil {
					coreErr(w, err)
					return
				}
				sort.SliceStable(rows, func(i, j int) bool { return rows[i].UpdatedAt.After(rows[j].UpdatedAt) })
				limit := wd.Limit
				if limit <= 0 {
					limit = 5
				}
				if len(rows) > limit {
					rows = rows[:limit]
				}
				writeJSON(w, http.StatusOK, map[string]any{"widget": wd, "rows": rows, "fields": res.Fields})
				return
			}
			q := wd.Query
			q.Dataset, q.Collection = ds, col
			res, err := p.agg().Aggregate(r.Context(), p, s, q)
			if err != nil {
				coreErr(w, err)
				return
			}
			out := map[string]any{"widget": wd, "result": res}
			if r, err := p.Resource(r.Context(), ds, col); err == nil {
				out["fields"] = r.Fields
			}
			writeJSON(w, http.StatusOK, out)
			return
		}
	}
	writeErr(w, http.StatusNotFound, "not_found", "Not found.")
}

func (p *Panel) handleAggregate(w http.ResponseWriter, r *http.Request, s Session) {
	res, ok := p.guard(w, r, s, "read")
	if !ok {
		return
	}
	q := AggregateQuery{
		Dataset: res.Dataset, Collection: res.Collection,
		Op: r.URL.Query().Get("op"), Field: r.URL.Query().Get("field"),
		GroupBy: r.URL.Query().Get("groupBy"), TimeField: r.URL.Query().Get("timeField"),
		Interval: r.URL.Query().Get("interval"),
	}
	if raw := r.URL.Query().Get("minGroupSize"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeErr(w, http.StatusUnprocessableEntity, "validation", "minGroupSize must be a non-negative integer.")
			return
		}
		q.MinGroupSize = n
	}
	out, err := p.agg().Aggregate(r.Context(), p, s, q)
	if err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
