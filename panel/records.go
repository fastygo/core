package panel

import (
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/sanitize"
	"github.com/fastygo/core/schema"
)

// Row is a record as the panel lists it.
type Row struct {
	ID        string         `json:"id"`
	Version   int64          `json:"version"`
	Data      map[string]any `json:"data"`
	CreatedAt time.Time      `json:"createdAt"`
	UpdatedAt time.Time      `json:"updatedAt"`
	DeletedAt *time.Time     `json:"deletedAt,omitempty"`
	DeletedBy string         `json:"deletedBy,omitempty"`
}

func rowOf(r domain.Record) Row {
	return Row{ID: r.ID, Version: r.Version, Data: r.Data, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (p *Panel) guard(w http.ResponseWriter, r *http.Request, s meta.Session, op string) (schema.Resource, bool) {
	res, err := p.Resource(r.Context(), r.PathValue("dataset"), r.PathValue("collection"))
	if err != nil {
		coreErr(w, err)
		return res, false
	}
	if !p.Can(r.Context(), s.Role, res.Key(), op) {
		writeErr(w, http.StatusForbidden, "forbidden", "Your role may not "+op+" this resource.")
		return res, false
	}
	return res, true
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			parts = append(parts, str(e))
		}
		return strings.Join(parts, ", ")
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

func compare(a, b any) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	if fa, ok := num(a); ok {
		if fb, ok := num(b); ok {
			switch {
			case fa < fb:
				return -1
			case fa > fb:
				return 1
			}
			return 0
		}
	}
	return strings.Compare(strings.ToLower(str(a)), strings.ToLower(str(b)))
}

type listQuery struct {
	Search  string
	Sort    string
	Desc    bool
	Filters map[string]string
	Ranges  map[string][2]string
	Tab     string
	Trash   bool
	Cursor  string
	PerPage int
}

func parseList(r *http.Request, res schema.Resource) listQuery {
	q := r.URL.Query()
	lq := listQuery{
		Search:  strings.TrimSpace(q.Get("q")),
		Filters: map[string]string{},
		Ranges:  map[string][2]string{},
		Tab:     q.Get("tab"),
		Trash:   q.Get("trash") == "1",
		Cursor:  strings.TrimSpace(q.Get("cursor")),
	}
	lq.Sort = strings.TrimSpace(q.Get("sort"))
	if strings.HasPrefix(lq.Sort, "-") {
		lq.Desc = true
		lq.Sort = lq.Sort[1:]
	}
	for k, v := range q {
		if f, ok := strings.CutPrefix(k, "filter."); ok && len(v) > 0 && v[0] != "" {
			if name, isFrom := strings.CutSuffix(f, ".from"); isFrom {
				rg := lq.Ranges[name]
				rg[0] = v[0]
				lq.Ranges[name] = rg
			} else if name, isTo := strings.CutSuffix(f, ".to"); isTo {
				rg := lq.Ranges[name]
				rg[1] = v[0]
				lq.Ranges[name] = rg
			} else {
				lq.Filters[f] = v[0]
			}
		}
	}
	limitStr := q.Get("limit")
	if limitStr == "" {
		limitStr = q.Get("perPage")
	}
	lq.PerPage, _ = strconv.Atoi(limitStr)
	if lq.PerPage <= 0 {
		lq.PerPage = 24
	}
	if lq.PerPage > 200 {
		lq.PerPage = 200
	}
	_ = res
	return lq
}

func encodeRowCursor(id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte("id:" + id))
}

func decodeRowCursor(cur string) string {
	if cur == "" {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(cur)
	if err != nil {
		return ""
	}
	if id, ok := strings.CutPrefix(string(raw), "id:"); ok {
		return id
	}
	return string(raw)
}

func pushedFilters(res schema.Resource, lq listQuery, includeTab bool) map[string]string {
	out := map[string]string{}
	for k, v := range lq.Filters {
		if v == "" {
			continue
		}
		if _, ok := res.Field(k); ok {
			out[k] = v
		}
	}
	if includeTab && lq.Tab != "" && res.TabField != "" {
		out[res.TabField] = lq.Tab
	}
	return out
}

// queryAllPushed streams records from the core cursor API with exact filters pushed down.
func (p *Panel) queryAllPushed(ctx context.Context, s meta.Session, res schema.Resource, filter map[string]string) ([]Row, error) {
	if res.TenantField != "" {
		merged := map[string]string{res.TenantField: activeTenantID(ctx)}
		for k, v := range filter {
			if k != res.TenantField {
				merged[k] = v
			}
		}
		filter = merged
	}
	out := []Row{}
	cursor := ""
	for {
		page, err := p.svc.QueryRecords(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, domain.Query{
			Filter: filter,
			Limit:  domain.MaxPageSize,
			Cursor: cursor,
		})
		if err != nil {
			return nil, err
		}
		for _, rec := range page.Records {
			if !recordInTenant(ctx, res, rec.Data) {
				continue
			}
			row := rowOf(rec)
			row.Data = p.stripPII(ctx, s, res, row.Data)
			out = append(out, row)
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	return out, nil
}

func (p *Panel) rows(ctx context.Context, s meta.Session, res schema.Resource, trash bool) ([]Row, error) {
	if trash {
		items, err := p.meta.Trash(ctx, activeTenantID(ctx), res.Dataset, res.Collection)
		if err != nil {
			return nil, err
		}
		out := make([]Row, 0, len(items))
		for _, t := range items {
			at := t.DeletedAt
			out = append(out, Row{ID: t.ID, Version: t.Version, Data: p.stripPII(ctx, s, res, t.Data), DeletedAt: &at, DeletedBy: t.DeletedBy})
		}
		return out, nil
	}
	return p.queryAllPushed(ctx, s, res, nil)
}

func matches(row Row, res schema.Resource, lq listQuery, ignoreTab bool) bool {
	if lq.Search != "" {
		needle := strings.ToLower(lq.Search)
		hit := strings.Contains(strings.ToLower(row.ID), needle)
		if !hit {
			for _, f := range res.Fields {
				if strings.Contains(strings.ToLower(str(row.Data[f.Name])), needle) {
					hit = true
					break
				}
			}
		}
		if !hit {
			return false
		}
	}
	for k, want := range lq.Filters {
		if str(row.Data[k]) != want {
			return false
		}
	}
	for k, rg := range lq.Ranges {
		val := str(row.Data[k])
		if rg[0] != "" && val < rg[0] {
			return false
		}
		if rg[1] != "" && val > rg[1] {
			return false
		}
	}
	if !ignoreTab && lq.Tab != "" && res.TabField != "" && str(row.Data[res.TabField]) != lq.Tab {
		return false
	}
	return true
}

func fieldValue(row Row, name string) any {
	switch name {
	case "id":
		return row.ID
	case "createdAt":
		return row.CreatedAt.Format(time.RFC3339)
	case "updatedAt":
		return row.UpdatedAt.Format(time.RFC3339)
	case "deletedAt":
		if row.DeletedAt != nil {
			return row.DeletedAt.Format(time.RFC3339)
		}
		return ""
	}
	return row.Data[name]
}

func sortRows(rows []Row, field string, desc bool) {
	sort.SliceStable(rows, func(i, j int) bool {
		c := compare(fieldValue(rows[i], field), fieldValue(rows[j], field))
		if c == 0 {
			c = strings.Compare(rows[i].ID, rows[j].ID)
		}
		if desc {
			return c > 0
		}
		return c < 0
	})
}

func computeTotals(res schema.Resource, rows []Row) map[string]float64 {
	totals := map[string]float64{}
	for _, f := range res.Fields {
		if f.Type == "integer" || f.Type == "number" || f.Type == "money" || f.Type == "decimal" {
			sum := 0.0
			for _, row := range rows {
				if v, ok := num(row.Data[f.Name]); ok {
					sum += v
				}
			}
			totals[f.Name] = sum
		}
	}
	return totals
}

func schemaTabs(res schema.Resource, rows []Row, includeCounts bool) []map[string]any {
	if res.TabField == "" {
		return []map[string]any{}
	}
	tabs := []map[string]any{}
	if includeCounts {
		counts := map[string]int{}
		for _, row := range rows {
			counts[str(row.Data[res.TabField])]++
		}
		tabs = append(tabs, map[string]any{"value": "", "count": len(rows)})
		keys := make([]string, 0, len(counts))
		for k := range counts {
			if k != "" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			tabs = append(tabs, map[string]any{"value": k, "count": counts[k]})
		}
		return tabs
	}
	tabs = append(tabs, map[string]any{"value": ""})
	if f, ok := res.Field(res.TabField); ok && len(f.Options) > 0 {
		for _, opt := range f.Options {
			tabs = append(tabs, map[string]any{"value": opt})
		}
	}
	return tabs
}

func (p *Panel) handleList(w http.ResponseWriter, r *http.Request, s meta.Session) {
	res, ok := p.guard(w, r, s, "read")
	if !ok {
		return
	}
	lq := parseList(r, res)
	trashCount := 0
	if counts, err := p.meta.TrashCounts(r.Context(), activeTenantID(r.Context())); err == nil {
		trashCount = counts[res.Key()]
	}

	// Fast path: direct keyset cursor query against fastygo/server with exact filters pushed down.
	fastPath := !lq.Trash && lq.Search == "" && len(lq.Ranges) == 0 && (lq.Sort == "" || (lq.Sort == "id" && !lq.Desc))
	if fastPath {
		coreFilter := pushedFilters(res, lq, true)
		if res.TenantField != "" {
			if coreFilter == nil {
				coreFilter = map[string]string{}
			}
			coreFilter[res.TenantField] = activeTenantID(r.Context())
		}
		page, err := p.svc.QueryRecords(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, domain.Query{
			Filter: coreFilter,
			Limit:  lq.PerPage,
			Cursor: lq.Cursor,
		})
		if err != nil {
			coreErr(w, err)
			return
		}
		rows := make([]Row, 0, len(page.Records))
		for _, rec := range page.Records {
			if !recordInTenant(r.Context(), res, rec.Data) {
				continue
			}
			rows = append(rows, rowOf(rec))
		}
		p.resolveRelations(r.Context(), s, res, rows)
		res = temporalResource(res, rows)

		cheapSinglePage := lq.Cursor == "" && page.NextCursor == ""
		// Tabs and totals cover every filtered row, not only the current page.
		allRows := rows
		if !cheapSinglePage {
			if all, err := p.queryAllPushed(r.Context(), s, res, pushedFilters(res, lq, false)); err == nil {
				allRows = all
			}
		}
		tabRows := make([]Row, 0, len(allRows))
		for _, row := range allRows {
			if matches(row, res, lq, true) {
				tabRows = append(tabRows, row)
			}
		}
		filteredRows := make([]Row, 0, len(allRows))
		for _, row := range allRows {
			if matches(row, res, lq, false) {
				filteredRows = append(filteredRows, row)
			}
		}
		tabs := schemaTabs(res, tabRows, true)
		totals := computeTotals(res, filteredRows)
		resp := map[string]any{
			"resource":       res,
			"records":        cleanMarkdownRows(res, rows, false),
			"nextCursor":     page.NextCursor,
			"hasMore":        page.NextCursor != "",
			"perPage":        lq.PerPage,
			"tabs":           tabs,
			"totals":         totals,
			"currencyTotals": currencyTotals(res, filteredRows),
			"trashCount":     trashCount,
			"total":          len(filteredRows),
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	// Filtered/sorted/searched path: push exact equality filters down to the core cursor API,
	// apply search/range/sort server-side, and paginate with a keyset cursor.
	var all []Row
	var err error
	if lq.Trash {
		all, err = p.rows(r.Context(), s, res, true)
	} else {
		// Push non-tab exact filters down; tab counts can be computed cheaply on the pushed set.
		all, err = p.queryAllPushed(r.Context(), s, res, pushedFilters(res, lq, false))
	}
	if err != nil {
		coreErr(w, err)
		return
	}
	tabs := []map[string]any{}
	if res.TabField != "" {
		tabRows := make([]Row, 0, len(all))
		for _, row := range all {
			if matches(row, res, lq, true) {
				tabRows = append(tabRows, row)
			}
		}
		tabs = schemaTabs(res, tabRows, true)
	}
	filtered := make([]Row, 0, len(all))
	for _, row := range all {
		if matches(row, res, lq, false) {
			filtered = append(filtered, row)
		}
	}
	sortField := lq.Sort
	if sortField == "" {
		if lq.Trash {
			sortField = "deletedAt"
			lq.Desc = true
		} else {
			sortField = "id"
		}
	}
	sortRows(filtered, sortField, lq.Desc)

	start := 0
	if afterID := decodeRowCursor(lq.Cursor); afterID != "" {
		start = len(filtered)
		for i, row := range filtered {
			if row.ID == afterID {
				start = i + 1
				break
			}
		}
	}
	end := start + lq.PerPage
	if end > len(filtered) {
		end = len(filtered)
	}
	page := filtered[start:end]
	nextCursor := ""
	if end < len(filtered) && len(page) > 0 {
		nextCursor = encodeRowCursor(page[len(page)-1].ID)
	}
	p.resolveRelations(r.Context(), s, res, page)
	res = temporalResource(res, filtered)
	totals := computeTotals(res, filtered)
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":       res,
		"records":        cleanMarkdownRows(res, page, false),
		"total":          len(filtered),
		"nextCursor":     nextCursor,
		"hasMore":        nextCursor != "",
		"perPage":        lq.PerPage,
		"tabs":           tabs,
		"totals":         totals,
		"currencyTotals": currencyTotals(res, filtered),
		"trashCount":     trashCount,
	})
}

// resolveRelations adds "<field>__label" for belongsTo and manyToMany values.
func (p *Panel) resolveRelations(ctx context.Context, s meta.Session, res schema.Resource, rows []Row) {
	p.resolveRelationsDepth(ctx, s, res, rows, 0)
}

func (p *Panel) resolveRelationsDepth(ctx context.Context, s meta.Session, res schema.Resource, rows []Row, depth int) {
	if len(rows) == 0 || depth > 3 {
		return
	}
	cache := map[string]map[string]string{}
	labels := func(target string) map[string]string {
		if m, ok := cache[target]; ok {
			return m
		}
		m := map[string]string{}
		if tr, err := p.Resource(ctx, res.Dataset, target); err == nil && p.Can(ctx, s.Role, tr.Key(), "read") {
			if recs, err := p.svc.ListRecords(ctx, p.Principal(ctx, s), res.Dataset, target); err == nil {
				targets := make([]Row, 0, len(recs))
				for _, rec := range recs {
					if !recordInTenant(ctx, tr, rec.Data) {
						continue
					}
					targets = append(targets, rowOf(rec))
				}
				// A related record may itself be titled by a relation (for example a child record titled by its parent).
				if tf, ok := tr.Field(tr.TitleField); ok && tf.Target != "" && tf.Target != target {
					p.resolveRelationsDepth(ctx, s, tr, targets, depth+1)
				}
				for _, rec := range targets {
					m[rec.ID] = recordLabel(tr, rec)
				}
			}
		}
		cache[target] = m
		return m
	}
	for i := range rows {
		for _, f := range res.Fields {
			if f.Target == "" {
				continue
			}
			m := labels(f.Target)
			v := rows[i].Data[f.Name]
			if list, ok := v.([]any); ok {
				out := make([]string, 0, len(list))
				for _, e := range list {
					if l, ok := m[str(e)]; ok {
						out = append(out, l)
					} else {
						out = append(out, str(e))
					}
				}
				rows[i].Data[f.Name+"__label"] = out
			} else if v != nil && str(v) != "" {
				if l, ok := m[str(v)]; ok {
					rows[i].Data[f.Name+"__label"] = l
				}
			}
		}
	}
}

// normalize cleans and checks input against the resource schema. The core validates types again.
func normalize(res schema.Resource, in map[string]any, partial bool) (map[string]any, map[string]string) {
	out := map[string]any{}
	errs := map[string]string{}
	for _, f := range res.Fields {
		v, present := in[f.Name]
		if f.Readonly {
			if present && f.Name != res.TenantField {
				errs[f.Name] = "readonly"
			}
			continue
		}
		if !present {
			if !partial && f.Required {
				errs[f.Name] = "required"
			}
			continue
		}
		if s, ok := v.(string); ok {
			v = strings.TrimSpace(s)
			if isMarkdownField(f) {
				v = strings.TrimSpace(sanitize.MarkdownSource(v.(string)))
			} else if f.Type == "text" && looksLikeHTML(s) {
				v = sanitize.HTML(s)
			}
		} else if isMarkdownField(f) {
			v = cleanMarkdownValue(v)
		}
		empty := v == nil || v == "" || (isEmptyList(v))
		if empty {
			if f.Required {
				errs[f.Name] = "required"
				continue
			}
			if partial {
				out[f.Name] = nil
			}
			continue
		}
		switch f.Type {
		case "integer", "money":
			if s, ok := v.(string); ok {
				n, err := strconv.ParseInt(s, 10, 64)
				if err != nil {
					errs[f.Name] = "integer"
					continue
				}
				v = n
			}
		case "number", "decimal":
			if s, ok := v.(string); ok {
				n, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
				if err != nil {
					errs[f.Name] = "number"
					continue
				}
				v = n
			}
		case "boolean":
			if s, ok := v.(string); ok {
				v = s == "true" || s == "1" || s == "on"
			}
		case "email":
			if s, ok := v.(string); !ok || !strings.Contains(s, "@") {
				errs[f.Name] = "email"
				continue
			}
		case "json":
			if s, ok := v.(string); ok {
				var parsed any
				if err := json.Unmarshal([]byte(s), &parsed); err != nil {
					errs[f.Name] = "json"
					continue
				}
				v = parsed
			}
		case "enum":
			if len(f.Options) > 0 && !contains(f.Options, str(v)) {
				errs[f.Name] = "option"
				continue
			}
		}
		out[f.Name] = v
	}
	return out, errs
}

func isEmptyList(v any) bool {
	l, ok := v.([]any)
	return ok && len(l) == 0
}

func looksLikeHTML(s string) bool {
	return strings.Contains(s, "<") && strings.Contains(s, ">")
}

func writeFieldErrs(w http.ResponseWriter, errs map[string]string) {
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{"code": "validation", "message": "Check the highlighted fields.", "fields": errs}})
}

func (p *Panel) activity(ctx context.Context, s meta.Session, res schema.Resource, id, action string) {
	_ = p.meta.LogActivity(ctx, meta.Activity{TenantID: activeTenantID(ctx), At: time.Now(), Actor: actor(s), Dataset: res.Dataset, Collection: res.Collection, RecordID: id, Action: action})
	switch action {
	case "created", "updated", "deleted", "restored", "deleted forever":
		url := "/r/" + res.Key()
		if id != "" && action != "deleted" && action != "deleted forever" {
			url += "/" + id
		}
		label := id
		if label == "" {
			label = res.Label
		}
		_ = p.meta.AddNotification(ctx, activeTenantID(ctx), s.Username, res.Singular+" "+action, label, url)
	}
}

func actor(s meta.Session) string {
	if s.Impersonator != "" {
		return s.Impersonator + " as " + s.Username
	}
	return s.Username
}

func (p *Panel) handleCreate(w http.ResponseWriter, r *http.Request, s meta.Session) {
	res, ok := p.guard(w, r, s, "create")
	if !ok {
		return
	}
	var body struct {
		ID   string         `json:"id"`
		Data map[string]any `json:"data"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	data, errs := normalize(res, body.Data, false)
	if len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	if errs := p.checkMediaFields(r.Context(), res, data); len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	for k, v := range data {
		if v == nil {
			delete(data, k)
		}
	}
	if errs := p.checkTreeParent(r.Context(), s, res, body.ID, data); len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	stampTenant(r.Context(), res, data)
	rec, err := p.svc.CreateRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, body.ID, data)
	if err != nil {
		coreErr(w, err)
		return
	}
	p.activity(r.Context(), s, res, rec.ID, "created")
	p.addHistory(r.Context(), res, actor(s), rec.ID, "created", nil, rec.Data)
	writeJSON(w, http.StatusCreated, markdownRow(res, rowOf(rec)))
}

func (p *Panel) handleGet(w http.ResponseWriter, r *http.Request, s meta.Session) {
	res, ok := p.guard(w, r, s, "read")
	if !ok {
		return
	}
	id := r.PathValue("id")
	rec, err := p.svc.GetRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, id)
	if err != nil {
		coreErr(w, err)
		return
	}
	if !recordInTenant(r.Context(), res, rec.Data) {
		writeErr(w, http.StatusNotFound, "not_found", "Not found.")
		return
	}
	row := rowOf(rec)
	row.Data = p.stripPII(r.Context(), s, res, row.Data)
	rows := []Row{row}
	p.resolveRelations(r.Context(), s, res, rows)
	res = temporalResource(res, rows)
	related := []map[string]any{}
	all, _ := p.resources(r.Context())
	for _, other := range all {
		if other.Dataset != res.Dataset || !p.Can(r.Context(), s.Role, other.Key(), "read") {
			continue
		}
		for _, f := range other.Fields {
			if f.Target != res.Collection || (f.Control != "belongsTo" && f.Control != "manyToMany") {
				continue
			}
			recs, err := p.svc.ListRecords(r.Context(), p.Principal(r.Context(), s), other.Dataset, other.Collection)
			if err != nil {
				continue
			}
			items := []Row{}
			for _, x := range recs {
				if !recordInTenant(r.Context(), other, x.Data) {
					continue
				}
				v := x.Data[f.Name]
				hit := str(v) == id
				if list, ok := v.([]any); ok {
					for _, e := range list {
						hit = hit || str(e) == id
					}
				}
				if hit {
					xr := rowOf(x)
					xr.Data = p.stripPII(r.Context(), s, other, xr.Data)
					items = append(items, xr)
				}
			}
			if len(items) > 50 {
				items = items[:50]
			}
			p.resolveRelations(r.Context(), s, other, items)
			other = temporalResource(other, items)
			items = cleanMarkdownRows(other, items, true)
			related = append(related, map[string]any{"resource": other, "field": f.Name, "records": items, "total": len(items)})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"resource": res, "record": markdownRow(res, rows[0]), "related": related})
}

func (p *Panel) handlePatch(w http.ResponseWriter, r *http.Request, s meta.Session) {
	res, ok := p.guard(w, r, s, "update")
	if !ok {
		return
	}
	var body struct {
		Version int64          `json:"version"`
		Data    map[string]any `json:"data"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	data, errs := normalize(res, body.Data, true)
	if len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	if errs := p.checkMediaFields(r.Context(), res, data); len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	if errs := p.checkTreeParent(r.Context(), s, res, r.PathValue("id"), data); len(errs) > 0 {
		writeFieldErrs(w, errs)
		return
	}
	if res.TenantField != "" {
		delete(data, res.TenantField)
		cur, err := p.svc.GetRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, r.PathValue("id"))
		if err != nil {
			coreErr(w, err)
			return
		}
		if !recordInTenant(r.Context(), res, cur.Data) {
			writeErr(w, http.StatusNotFound, "not_found", "Not found.")
			return
		}
	}
	var beforePatch map[string]any
	if prev, err := p.svc.GetRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, r.PathValue("id")); err == nil {
		beforePatch = prev.Data
	}
	rec, err := p.svc.PatchRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, r.PathValue("id"), data, body.Version)
	if err != nil {
		coreErr(w, err)
		return
	}
	p.activity(r.Context(), s, res, rec.ID, "updated")
	p.addHistory(r.Context(), res, actor(s), rec.ID, "updated", beforePatch, rec.Data)
	writeJSON(w, http.StatusOK, markdownRow(res, rowOf(rec)))
}

// softDelete copies the record into the trash, then deletes it from the core.
// The two stores cannot share a transaction, so a failed core deletion is compensated
// by restoring the previous trash state. A record is never removed before its copy is saved.
func (p *Panel) softDelete(ctx context.Context, s meta.Session, res schema.Resource, id string) error {
	p.trashMu.Lock()
	defer p.trashMu.Unlock()
	rec, err := p.svc.GetRecord(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, id)
	if err != nil {
		return err
	}
	if !recordInTenant(ctx, res, rec.Data) {
		return domain.ErrNotFound
	}
	item := meta.TrashItem{TenantID: activeTenantID(ctx), Dataset: res.Dataset, Collection: res.Collection, ID: id, Data: rec.Data, Version: rec.Version, CreatedAt: rec.CreatedAt.Format(time.RFC3339), DeletedAt: time.Now(), DeletedBy: actor(s)}
	previous, err := p.meta.StageTrash(ctx, item)
	if err != nil {
		return fmt.Errorf("save record to trash: %w", err)
	}
	if _, err := p.svc.DeleteRecord(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, id); err != nil {
		// The request may have been canceled; compensation must still run.
		cleanup := context.WithoutCancel(ctx)
		// Keep the trash copy unless the core record is confirmed to still exist.
		if _, checkErr := p.svc.GetRecord(cleanup, domain.OfflinePrincipal{}, res.Dataset, res.Collection, id); checkErr != nil {
			p.log.Error("trash: core deletion failed; keeping trash copy", "dataset", res.Dataset, "collection", res.Collection, "id", id, "error", err, "check", checkErr)
			return fmt.Errorf("delete record: %w", errors.Join(err, checkErr))
		}
		var rollbackErr error
		if previous != nil {
			rollbackErr = p.meta.PutTrash(cleanup, *previous)
		} else {
			rollbackErr = p.meta.DropTrash(cleanup, item.TenantID, res.Dataset, res.Collection, id)
		}
		if rollbackErr != nil {
			p.log.Error("trash: rollback failed", "dataset", res.Dataset, "collection", res.Collection, "id", id, "error", rollbackErr)
			return fmt.Errorf("delete record: %w", errors.Join(err, fmt.Errorf("roll back trash: %w", rollbackErr)))
		}
		return err
	}
	p.activity(ctx, s, res, id, "deleted")
	_ = p.meta.AddHistory(ctx, activeTenantID(ctx), actor(s), res.Dataset, res.Collection, id, "deleted", nil, nil)
	return nil
}

func (p *Panel) restore(ctx context.Context, s meta.Session, res schema.Resource, id string) error {
	p.trashMu.Lock()
	defer p.trashMu.Unlock()
	tid := activeTenantID(ctx)
	t, err := p.meta.TrashItem(ctx, tid, res.Dataset, res.Collection, id)
	if err != nil {
		return fmt.Errorf("%w: not in trash", domain.ErrNotFound)
	}
	if _, err := p.svc.CreateRecord(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, id, t.Data); err != nil {
		return err
	}
	if err := p.meta.DropTrash(ctx, tid, res.Dataset, res.Collection, id); err != nil {
		return err
	}
	p.activity(ctx, s, res, id, "restored")
	return nil
}

func (p *Panel) forceDelete(ctx context.Context, res schema.Resource, id string) error {
	p.trashMu.Lock()
	defer p.trashMu.Unlock()
	if err := p.runErasureHooks(ctx, res, id); err != nil {
		return err
	}
	tid := activeTenantID(ctx)
	if err := p.meta.DropTrash(ctx, tid, res.Dataset, res.Collection, id); err != nil {
		return err
	}
	if err := p.meta.PutErasureTombstone(ctx, tid, res.Dataset, res.Collection, id); err != nil {
		return err
	}
	return p.meta.DeleteHistoryForRecord(ctx, tid, res.Dataset, res.Collection, id)
}

// RecordErasure writes an erasure tombstone and removes history for a permanently erased or anonymized record.
func (p *Panel) RecordErasure(ctx context.Context, dataset, collection, id string) error {
	tid := activeTenantID(ctx)
	if err := p.meta.PutErasureTombstone(ctx, tid, dataset, collection, id); err != nil {
		return err
	}
	return p.meta.DeleteHistoryForRecord(ctx, tid, dataset, collection, id)
}

func (p *Panel) handleDelete(w http.ResponseWriter, r *http.Request, s meta.Session) {
	force := r.URL.Query().Get("force") == "1"
	op := "delete"
	if force {
		op = "forceDelete"
	}
	res, ok := p.guard(w, r, s, op)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if force {
		if err := p.forceDelete(r.Context(), res, id); err != nil {
			coreErr(w, err)
			return
		}
		p.activity(r.Context(), s, res, id, "deleted forever")
	} else if err := p.softDelete(r.Context(), s, res, id); err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (p *Panel) handleBulk(w http.ResponseWriter, r *http.Request, s meta.Session) {
	var body struct {
		Action string         `json:"action"`
		IDs    []string       `json:"ids"`
		Data   map[string]any `json:"data"`
	}
	if err := decode(r, &body); err != nil || len(body.IDs) == 0 || len(body.IDs) > 500 {
		writeErr(w, http.StatusBadRequest, "bad_request", "Invalid request.")
		return
	}
	op := map[string]string{"delete": "delete", "restore": "restore", "forceDelete": "forceDelete", "update": "update"}[body.Action]
	if op == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "Unknown action.")
		return
	}
	res, ok := p.guard(w, r, s, op)
	if !ok {
		return
	}
	done := 0
	failed := map[string]string{}
	var patch map[string]any
	if body.Action == "update" {
		var errs map[string]string
		patch, errs = normalize(res, body.Data, true)
		if len(errs) > 0 {
			writeFieldErrs(w, errs)
			return
		}
		if errs := p.checkMediaFields(r.Context(), res, patch); len(errs) > 0 {
			writeFieldErrs(w, errs)
			return
		}
	}
	for _, id := range body.IDs {
		var err error
		switch body.Action {
		case "delete":
			err = p.softDelete(r.Context(), s, res, id)
		case "restore":
			err = p.restore(r.Context(), s, res, id)
		case "forceDelete":
			err = p.forceDelete(r.Context(), res, id)
			if err == nil {
				p.activity(r.Context(), s, res, id, "deleted forever")
			}
		case "update":
			if res.TenantField != "" {
				delete(patch, res.TenantField)
			}
			var cur domain.Record
			cur, err = p.svc.GetRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, id)
			if err != nil {
				failed[id] = err.Error()
				continue
			}
			if !recordInTenant(r.Context(), res, cur.Data) {
				failed[id] = domain.ErrNotFound.Error()
				continue
			}
			_, err = p.svc.PatchRecord(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, id, patch, cur.Version)
			if err == nil {
				p.activity(r.Context(), s, res, id, "updated")
			}
		}
		if err != nil {
			failed[id] = err.Error()
			continue
		}
		done++
	}
	writeJSON(w, http.StatusOK, map[string]any{"done": done, "failed": failed})
}

// csvSafe prevents spreadsheet formula injection.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (p *Panel) handleExport(w http.ResponseWriter, r *http.Request, s meta.Session) {
	res, ok := p.guard(w, r, s, "export")
	if !ok {
		return
	}
	lq := parseList(r, res)
	all, err := p.rows(r.Context(), s, res, lq.Trash)
	if err != nil {
		coreErr(w, err)
		return
	}
	filtered := []Row{}
	for _, row := range all {
		if matches(row, res, lq, false) {
			filtered = append(filtered, row)
		}
	}
	sortRows(filtered, lq.Sort, lq.Desc)
	if ids := r.URL.Query().Get("ids"); ids != "" {
		want := strings.Split(ids, ",")
		kept := filtered[:0]
		for _, row := range filtered {
			if contains(want, row.ID) {
				kept = append(kept, row)
			}
		}
		filtered = kept
	}
	filtered = cleanMarkdownRows(res, filtered, false)
	if strings.HasSuffix(r.URL.Path, "/export.json") {
		exportMarkdownFilename(w, res.Collection, cleanMarkdownRows(res, filtered, true))
		p.activity(r.Context(), s, res, "", "exported")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", res.Collection+".csv"))
	_, _ = io.WriteString(w, "\ufeff")
	cw := csv.NewWriter(w)
	header := []string{"id"}
	for _, f := range res.Fields {
		header = append(header, f.Name)
	}
	header = append(header, "createdAt", "updatedAt")
	_ = cw.Write(header)
	for _, row := range filtered {
		line := []string{row.ID}
		for _, f := range res.Fields {
			line = append(line, csvSafe(str(row.Data[f.Name])))
		}
		line = append(line, row.CreatedAt.Format(time.RFC3339), row.UpdatedAt.Format(time.RFC3339))
		_ = cw.Write(line)
	}
	cw.Flush()
	p.activity(r.Context(), s, res, "", "exported")
}

// handleOptions lists picker options of a resource for belongsTo / manyToMany controls.
func (p *Panel) handleOptions(w http.ResponseWriter, r *http.Request, s meta.Session) {
	res, ok := p.guard(w, r, s, "read")
	if !ok {
		return
	}
	recs, err := p.svc.ListRecords(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection)
	if err != nil {
		coreErr(w, err)
		return
	}
	q := strings.ToLower(r.URL.Query().Get("q"))
	out := []map[string]string{}
	optionRows := make([]Row, 0, len(recs))
	for _, rec := range recs {
		if !recordInTenant(r.Context(), res, rec.Data) {
			continue
		}
		optionRows = append(optionRows, rowOf(rec))
	}
	p.resolvedLabelRows(r.Context(), s, res, optionRows)
	for _, rec := range optionRows {
		label := recordLabel(res, rec)
		if q != "" && !strings.Contains(strings.ToLower(label), q) {
			continue
		}
		out = append(out, map[string]string{"id": rec.ID, "label": label})
		if len(out) >= 50 {
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": out})
}

func (p *Panel) handleSearch(w http.ResponseWriter, r *http.Request, s meta.Session) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	rs, err := p.resources(r.Context())
	if err != nil {
		coreErr(w, err)
		return
	}
	groups := []map[string]any{}
	for _, res := range rs {
		if !p.Can(r.Context(), s.Role, res.Key(), "read") {
			continue
		}
		hit := q != "" && strings.Contains(strings.ToLower(res.Label), q)
		items := []map[string]string{}
		if q != "" {
			recs, err := p.svc.ListRecords(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection)
			if err == nil {
				rows := make([]Row, 0, len(recs))
				for _, rec := range recs {
					if !recordInTenant(r.Context(), res, rec.Data) {
						continue
					}
					rows = append(rows, rowOf(rec))
				}
				p.resolveRelations(r.Context(), s, res, rows)
				for _, rec := range rows {
					label := recordLabel(res, rec)
					match := strings.Contains(strings.ToLower(label), q) || strings.Contains(strings.ToLower(rec.ID), q)
					if !match {
						for _, f := range res.Fields {
							if !f.PII && (strings.Contains(strings.ToLower(str(rec.Data[f.Name])), q) ||
								(f.Target != "" && strings.Contains(strings.ToLower(str(rec.Data[f.Name+"__label"])), q))) {
								match = true
								break
							}
						}
					}
					if match {
						items = append(items, map[string]string{"id": rec.ID, "label": label})
					}
					if len(items) >= 5 {
						break
					}
				}
			}
		}
		if hit || len(items) > 0 {
			groups = append(groups, map[string]any{"resource": res, "records": items})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

func (p *Panel) filterActivity(ctx context.Context, s meta.Session, items []meta.Activity) []meta.Activity {
	out := make([]meta.Activity, 0, len(items))
	for _, a := range items {
		if a.Dataset == "" || a.Collection == "" {
			continue
		}
		if !p.datasetAllowed(ctx, a.Dataset) {
			continue
		}
		if !p.Can(ctx, s.Role, a.Dataset+"/"+a.Collection, "read") {
			continue
		}
		out = append(out, a)
	}
	return out
}

func (p *Panel) stripPII(ctx context.Context, s meta.Session, res schema.Resource, data map[string]any) map[string]any {
	if data == nil || p.Can(ctx, s.Role, res.Key(), "pii") {
		return data
	}
	hasPII := false
	for _, f := range res.Fields {
		if f.PII {
			hasPII = true
			break
		}
	}
	if !hasPII {
		return data
	}
	clean := make(map[string]any, len(data))
	for k, v := range data {
		clean[k] = v
	}
	for _, f := range res.Fields {
		if f.PII {
			delete(clean, f.Name)
		}
	}
	return clean
}

func (p *Panel) handleActivity(w http.ResponseWriter, r *http.Request, s meta.Session) {
	items, err := p.meta.RecentActivity(r.Context(), activeTenantID(r.Context()), 20)
	if err != nil {
		coreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"activity": p.filterActivity(r.Context(), s, items)})
}

// checkMediaFields requires a media attachment field to hold the digest of an upload
// that belongs to the active tenant, so a record cannot point at another tenant's file.
func (p *Panel) checkMediaFields(ctx context.Context, res schema.Resource, data map[string]any) map[string]string {
	errs := map[string]string{}
	for _, f := range res.Fields {
		v, ok := data[f.Name]
		if !ok || v == nil || v == "" {
			continue
		}
		switch f.Control {
		case "media":
			digest, ok := v.(string)
			if !ok || !p.tenantHasMedia(ctx, digest) {
				errs[f.Name] = "media"
			}
		case "gallery":
			items, ok := toStringSlice(v)
			if !ok {
				errs[f.Name] = "media"
				continue
			}
			for _, digest := range items {
				if digest == "" || !p.tenantHasMedia(ctx, digest) {
					errs[f.Name] = "media"
					break
				}
			}
		case "repeater":
			arr, ok := v.([]any)
			if !ok {
				errs[f.Name] = "repeater"
				continue
			}
			for _, item := range arr {
				if _, isMap := item.(map[string]any); !isMap {
					errs[f.Name] = "repeater"
					break
				}
			}
		}
	}
	return errs
}

func toStringSlice(v any) ([]string, bool) {
	switch x := v.(type) {
	case []string:
		return x, true
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}

// tenantHasMedia reports whether the active tenant has an upload with this digest.
func (p *Panel) tenantHasMedia(ctx context.Context, digest string) bool {
	recs, err := p.mediaRecords(ctx)
	if err != nil {
		return false
	}
	tid := activeTenantID(ctx)
	for _, rec := range recs {
		if str(rec.Data["digest"]) == digest && (str(rec.Data["tenant"]) == tid || str(rec.Data["tenant"]) == "") {
			return true
		}
	}
	return false
}
