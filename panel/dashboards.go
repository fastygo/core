package panel

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
)

// Widget is one dashboard widget registered by a module or app.
type Widget struct {
	ID     string            `json:"id"`
	Title  string            `json:"title"`
	Titles map[string]string `json:"titles,omitempty"`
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
	ID      string            `json:"id"`
	Title   string            `json:"title"`
	Titles  map[string]string `json:"titles,omitempty"`
	Widgets []Widget          `json:"widgets"`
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

func (p *Panel) widgetCatalog(ctx context.Context, s Session) (map[string]Widget, []map[string]any) {
	byKey := map[string]Widget{}
	list := []map[string]any{}
	for _, d := range p.dashboards {
		for _, wd := range d.Widgets {
			if !p.Can(ctx, s.Role, wd.Resource, "read") {
				continue
			}
			key := d.ID + "/" + wd.ID
			byKey[key] = wd
			list = append(list, map[string]any{"key": key, "dashboard": d.ID, "id": wd.ID, "title": wd.Title, "type": wd.Type, "resource": wd.Resource})
		}
	}
	return byKey, list
}

func (p *Panel) handleDashboards(w http.ResponseWriter, r *http.Request, s Session) {
	ctx := r.Context()
	out := []map[string]any{}
	for _, d := range p.dashboards {
		widgets := []Widget{}
		for _, wd := range d.Widgets {
			if p.Can(ctx, s.Role, wd.Resource, "read") {
				widgets = append(widgets, wd)
			}
		}
		if len(widgets) > 0 {
			item := map[string]any{"id": d.ID, "title": d.Title, "widgets": widgets, "builtin": true}
			if len(d.Titles) > 0 {
				item["titles"] = d.Titles
			}
			out = append(out, item)
		}
	}
	byKey, catalog := p.widgetCatalog(ctx, s)
	if userDashes, err := p.meta.ListUserDashboards(ctx, activeTenantID(ctx), actor(s)); err == nil {
		for _, ud := range userDashes {
			widgets := []Widget{}
			keys := []string{}
			for _, k := range ud.Widgets {
				if wd, ok := byKey[k]; ok {
					wd.ID = strings.ReplaceAll(k, "/", "__")
					widgets = append(widgets, wd)
					keys = append(keys, k)
				}
			}
			out = append(out, map[string]any{
				"id":         ud.ID,
				"title":      ud.Title,
				"owner":      ud.Owner,
				"shared":     ud.Shared,
				"widgetKeys": keys,
				"widgets":    widgets,
				"builtin":    false,
				"canEdit":    ud.Owner == actor(s) || s.Role == "admin",
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"dashboards": out, "catalog": catalog})
}

func (p *Panel) handleDashboardCreate(w http.ResponseWriter, r *http.Request, s Session) {
	var body struct {
		Title   string   `json:"title"`
		Shared  bool     `json:"shared"`
		Widgets []string `json:"widgets"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		writeFieldErrs(w, map[string]string{"title": "required"})
		return
	}
	byKey, _ := p.widgetCatalog(r.Context(), s)
	valid := []string{}
	for _, k := range body.Widgets {
		if _, ok := byKey[k]; !ok {
			writeFieldErrs(w, map[string]string{"widgets": "invalid"})
			return
		}
		valid = append(valid, k)
	}
	now := time.Now().UTC()
	ud := meta.UserDashboard{
		ID:        "ud_" + randomToken(8),
		TenantID:  activeTenantID(r.Context()),
		Owner:     actor(s),
		Title:     title,
		Shared:    body.Shared,
		Widgets:   valid,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := p.meta.PutUserDashboard(r.Context(), ud); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"dashboard": ud})
}

func (p *Panel) handleDashboardUpdate(w http.ResponseWriter, r *http.Request, s Session) {
	tid := activeTenantID(r.Context())
	ud, err := p.meta.GetUserDashboard(r.Context(), tid, r.PathValue("id"))
	if err != nil {
		coreErr(w, err)
		return
	}
	if ud.Owner != actor(s) && s.Role != "admin" {
		writeErr(w, http.StatusForbidden, "forbidden", "Forbidden.")
		return
	}
	var body struct {
		Title   string   `json:"title"`
		Shared  *bool    `json:"shared"`
		Widgets []string `json:"widgets"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	if t := strings.TrimSpace(body.Title); t != "" {
		ud.Title = t
	}
	if body.Shared != nil {
		ud.Shared = *body.Shared
	}
	if body.Widgets != nil {
		byKey, _ := p.widgetCatalog(r.Context(), s)
		valid := []string{}
		for _, k := range body.Widgets {
			if _, ok := byKey[k]; !ok {
				writeFieldErrs(w, map[string]string{"widgets": "invalid"})
				return
			}
			valid = append(valid, k)
		}
		ud.Widgets = valid
	}
	if err := p.meta.PutUserDashboard(r.Context(), ud); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dashboard": ud})
}

func (p *Panel) handleDashboardDelete(w http.ResponseWriter, r *http.Request, s Session) {
	tid := activeTenantID(r.Context())
	ud, err := p.meta.GetUserDashboard(r.Context(), tid, r.PathValue("id"))
	if err != nil {
		coreErr(w, err)
		return
	}
	if ud.Owner != actor(s) && s.Role != "admin" {
		writeErr(w, http.StatusForbidden, "forbidden", "Forbidden.")
		return
	}
	if err := p.meta.DeleteUserDashboard(r.Context(), tid, ud.ID); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (p *Panel) serveWidget(w http.ResponseWriter, r *http.Request, s Session, wd Widget) {
	if !p.Can(r.Context(), s.Role, wd.Resource, "read") {
		writeErr(w, http.StatusNotFound, "not_found", "Not found.")
		return
	}
	ds, col := splitResource(wd.Resource)
	if err := p.CheckTenantCollection(r.Context(), ds, col); err != nil {
		coreErr(w, err)
		return
	}
	if wd.Type == "table" {
		res, err := p.Resource(r.Context(), ds, col)
		if err != nil {
			writeErr(w, http.StatusNotFound, "not_found", "Not found.")
			return
		}
		limit := wd.Limit
		if limit <= 0 {
			limit = 5
		}
		pf, pushable := p.ResolveRecordPolicy(r.Context(), s, res, "read")
		polEqs, polPreds, denied, exact := pf.ToStorageFiltersForResource(res)
		if denied {
			writeJSON(w, http.StatusOK, map[string]any{"widget": wd, "rows": []Row{}, "fields": res.Fields})
			return
		}
		var rows []Row
		if ta, ok := p.agg().(TableAggregator); ok {
			rows, err = ta.QueryTable(r.Context(), p, s, res, limit)
			if err != nil {
				coreErr(w, err)
				return
			}
			filtered := make([]Row, 0, len(rows))
			for _, row := range rows {
				if !recordInTenant(r.Context(), res, row.Data) || !p.canRecord(r.Context(), s, res, "read", row) {
					continue
				}
				row.Data = p.stripPII(r.Context(), s, res, row.Data)
				filtered = append(filtered, row)
			}
			rows = filtered
		} else if stq, ok := p.getStoreAggregator().(StoreTableQuerier); ok && pushable && exact {
			var eqs []domain.Eq
			if res.TenantField != "" {
				eqs = append(eqs, domain.Eq{Field: res.TenantField, Value: activeTenantID(r.Context())})
			}
			eqs = append(eqs, polEqs...)
			recs, err := stq.QueryTable(r.Context(), res.Dataset, res.Collection, StoreTableQuery{
				Filters:    eqs,
				Predicates: polPreds,
				OrderBy:    "updatedAt",
				Desc:       true,
				Limit:      limit,
			})
			if err != nil {
				coreErr(w, err)
				return
			}
			rows = make([]Row, 0, len(recs))
			for _, rec := range recs {
				if !recordInTenant(r.Context(), res, rec.Data) {
					continue
				}
				row := rowOf(rec)
				row.Data = p.stripPII(r.Context(), s, res, row.Data)
				rows = append(rows, row)
			}
		} else if pushable && exact {
			var eqs []domain.Eq
			if res.TenantField != "" {
				eqs = append(eqs, domain.Eq{Field: res.TenantField, Value: activeTenantID(r.Context())})
			}
			eqs = append(eqs, polEqs...)
			sq := domain.ListQuery{
				Filters:    eqs,
				Predicates: polPreds,
				Limit:      limit,
			}
			// Push ORDER BY ... LIMIT to SQL when a declared non-PII timestamp field exists.
			piiOK := p.Can(r.Context(), s.Role, res.Key(), "pii")
			for _, cand := range []string{"updatedAt", "lastActivityAt", "createdAt"} {
				if f, ok := res.Field(cand); ok && (!f.PII || piiOK) {
					sq.OrderBy = []domain.SortField{{Field: cand, Desc: true}}
					break
				}
			}
			if len(sq.OrderBy) > 0 && domain.IsSystemTimeField(sq.OrderBy[0].Field) {
				// The declared field stores its own value in record data; preserve
				// ordering by that value instead of the system timestamp.
				field := sq.OrderBy[0].Field
				rows, err = p.queryAllServer(r.Context(), s, res, domain.ListQuery{Filters: sq.Filters, Predicates: sq.Predicates})
				if err != nil {
					coreErr(w, err)
					return
				}
				sortDataTimestampRows(rows, field)
			} else {
				page, err := p.svc.ListRecordsQuery(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, sq)
				if err != nil {
					coreErr(w, err)
					return
				}
				rows = make([]Row, 0, len(page.Records))
				for _, rec := range page.Records {
					if !recordInTenant(r.Context(), res, rec.Data) {
						continue
					}
					row := rowOf(rec)
					row.Data = p.stripPII(r.Context(), s, res, row.Data)
					rows = append(rows, row)
				}
			}
		} else {
			rows, err = p.queryAllPushed(r.Context(), s, res, nil)
			if err != nil {
				coreErr(w, err)
				return
			}
			sort.SliceStable(rows, func(i, j int) bool { return rows[i].UpdatedAt.After(rows[j].UpdatedAt) })
		}
		if len(rows) > limit {
			rows = rows[:limit]
		}
		writeJSON(w, http.StatusOK, map[string]any{"widget": wd, "rows": cleanMarkdownRows(res, rows, false), "fields": res.Fields})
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
	if rr, err := p.Resource(r.Context(), ds, col); err == nil {
		out["fields"] = rr.Fields
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *Panel) handleDashboardWidget(w http.ResponseWriter, r *http.Request, s Session) {
	id, wid := r.PathValue("id"), r.PathValue("widget")
	for _, d := range p.dashboards {
		if d.ID != id {
			continue
		}
		for _, wd := range d.Widgets {
			if wd.ID == wid {
				p.serveWidget(w, r, s, wd)
				return
			}
		}
	}
	if ud, err := p.meta.GetUserDashboard(r.Context(), activeTenantID(r.Context()), id); err == nil {
		if ud.Owner == actor(s) || ud.Shared {
			byKey, _ := p.widgetCatalog(r.Context(), s)
			for _, k := range ud.Widgets {
				if strings.ReplaceAll(k, "/", "__") == wid {
					if wd, ok := byKey[k]; ok {
						wd.ID = wid
						p.serveWidget(w, r, s, wd)
						return
					}
				}
			}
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
