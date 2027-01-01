package panel

import (
	"context"
	"encoding/base64"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

type listQuery struct {
	Search     string
	Sort       string
	Desc       bool
	Filters    map[string]string
	Ranges     map[string][2]string
	Predicates []domain.Filter
	QueryErr   error
	Tab        string
	Trash      bool
	Cursor     string
	PerPage    int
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
			} else if strings.HasSuffix(f, ".contains") || strings.HasSuffix(f, ".in") || strings.HasSuffix(f, ".hasAny") || strings.HasSuffix(f, ".tags") {
				// Handled by parsePredicatesFromRequest below.
			} else {
				lq.Filters[f] = v[0]
			}
		}
	}
	if eqs, preds, err := parsePredicatesFromRequest(r); err != nil {
		lq.QueryErr = err
	} else {
		for _, eq := range eqs {
			lq.Filters[eq.Field] = eq.Value
		}
		lq.Predicates = preds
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

// streamPushed streams records matching filter and active record policies without
// buffering the full result set in memory.
func (p *Panel) streamPushed(ctx context.Context, s meta.Session, res schema.Resource, filter map[string]string, fn func(Row) error) error {
	pf, pushable := p.ResolveRecordPolicy(ctx, s, res, "read")
	polEqs, polPreds, denied, exact := pf.ToStorageFiltersForResource(res)
	if denied {
		return nil
	}
	var eqs []domain.Eq
	if res.TenantField != "" {
		eqs = append(eqs, domain.Eq{Field: res.TenantField, Value: activeTenantID(ctx)})
	}
	for k, v := range filter {
		if k != res.TenantField && v != "" {
			eqs = append(eqs, domain.Eq{Field: k, Value: v})
		}
	}
	eqs = append(eqs, polEqs...)
	sq := domain.ListQuery{
		Filters:    eqs,
		Predicates: polPreds,
	}
	needCheck := !pushable || !exact
	return p.svc.StreamRecords(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, sq, func(rec domain.Record) error {
		if !recordInTenant(ctx, res, rec.Data) {
			return nil
		}
		row := rowOf(rec)
		if needCheck && !p.canRecord(ctx, s, res, "read", row) {
			return nil
		}
		row.Data = p.stripPII(ctx, s, res, row.Data)
		return fn(row)
	})
}

// queryAllPushed streams records from the core storage API with exact filters
// and declarative record-policy predicates pushed down to WHERE.
func (p *Panel) queryAllPushed(ctx context.Context, s meta.Session, res schema.Resource, filter map[string]string) ([]Row, error) {
	pf, pushable := p.ResolveRecordPolicy(ctx, s, res, "read")
	polEqs, polPreds, denied, exact := pf.ToStorageFiltersForResource(res)
	if denied {
		return []Row{}, nil
	}
	var eqs []domain.Eq
	if res.TenantField != "" {
		eqs = append(eqs, domain.Eq{Field: res.TenantField, Value: activeTenantID(ctx)})
	}
	for k, v := range filter {
		if k != res.TenantField && v != "" {
			eqs = append(eqs, domain.Eq{Field: k, Value: v})
		}
	}
	eqs = append(eqs, polEqs...)
	sq := domain.ListQuery{
		Filters:    eqs,
		Predicates: polPreds,
	}
	needCheck := !pushable || !exact
	out := []Row{}
	err := p.svc.StreamRecords(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, sq, func(rec domain.Record) error {
		if !recordInTenant(ctx, res, rec.Data) {
			return nil
		}
		row := rowOf(rec)
		if needCheck && !p.canRecord(ctx, s, res, "read", row) {
			return nil
		}
		row.Data = p.stripPII(ctx, s, res, row.Data)
		out = append(out, row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (p *Panel) rows(ctx context.Context, s meta.Session, res schema.Resource, trash bool) ([]Row, error) {
	if err := p.CheckTenantCollection(ctx, res.Dataset, res.Collection); err != nil {
		return nil, err
	}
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
	if len(lq.Ranges) > 0 || len(lq.Predicates) > 0 {
		// Reuse fastygo/server's exact predicate semantics (numeric/date range, Unicode contains, in, hasAny).
		sq := buildServerListQuery(context.Background(), res, lq, !ignoreTab)
		sq.Filters = nil // Equality filters already checked above; avoid tenant mismatch on trash items.
		if !sq.MatchesList(row.Data) {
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
	if lq.QueryErr != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", lq.QueryErr.Error())
		return
	}
	if err := p.checkPIIFilters(r.Context(), s, res, lq); err != nil {
		coreErr(w, err)
		return
	}
	trashCount := 0
	if counts, err := p.meta.TrashCounts(r.Context(), activeTenantID(r.Context())); err == nil {
		trashCount = counts[res.Key()]
	}

	customTabs := p.visibleTabs(r.Context(), s.Role, res)
	var activeCustomTab *Tab
	if len(customTabs) > 0 && lq.Tab != "" {
		if ct, ok := findCustomTab(customTabs, lq.Tab); ok {
			activeCustomTab = &ct
		}
	}

	// Resolve declarative record policies so pushable WHERE predicates can run directly in SQL.
	hasRecPolicies := !hasRole(s.Role, "admin") && p.hasRecordPolicies(res.Dataset, res.Collection)
	polFilter, polPushable := p.ResolveRecordPolicy(r.Context(), s, res, "read")
	polEqs, polPreds, polDenied, polExact := polFilter.ToStorageFiltersForResource(res)
	if !lq.Trash && polDenied {
		writeJSON(w, http.StatusOK, map[string]any{
			"resource":       res,
			"records":        []Row{},
			"nextCursor":     "",
			"hasMore":        false,
			"perPage":        lq.PerPage,
			"tabs":           []map[string]any{},
			"totals":         map[string]float64{},
			"currencyTotals": map[string]map[string]float64{},
			"trashCount":     trashCount,
			"total":          0,
		})
		return
	}
	appendPolicy := func(sq domain.ListQuery) domain.ListQuery {
		if len(polEqs) > 0 {
			sq.Filters = append(sq.Filters, polEqs...)
		}
		if len(polPreds) > 0 {
			sq.Predicates = append(sq.Predicates, polPreds...)
		}
		return sq
	}
	// Fast path: direct keyset cursor query against fastygo/server with exact filters AND SQL predicates pushed down.
	policyFullyPushed := !hasRecPolicies || (polPushable && polExact)
	fastPath := !lq.Trash && !listHasDataTimestampPredicates(lq, res) && policyFullyPushed && activeCustomTab == nil && lq.Search == "" && (lq.Sort == "" || (lq.Sort == "id" && !lq.Desc))
	if fastPath {
		sq := appendPolicy(buildServerListQuery(r.Context(), res, lq, true))
		sq.Limit = lq.PerPage
		sq.Cursor = lq.Cursor
		page, err := p.svc.ListRecordsQuery(r.Context(), p.Principal(r.Context(), s), res.Dataset, res.Collection, sq)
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

		cheapSinglePage := lq.Cursor == "" && page.NextCursor == "" && lq.Tab == ""
		// Tabs and totals cover every filtered row, not only the current page.
		allRows := rows
		if !cheapSinglePage {
			if all, err := p.queryAllServer(r.Context(), s, res, appendPolicy(pushedListQuery(r.Context(), res, lq, false))); err == nil {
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
		var tabs []map[string]any
		if len(customTabs) > 0 {
			tabs = buildCustomTabs(customTabs, tabRows, true)
		} else {
			tabs = schemaTabs(res, tabRows, true)
		}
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
		// Push non-tab exact filters and SQL predicates down; tab counts are computed on the pushed set.
		all, err = p.queryAllServer(r.Context(), s, res, appendPolicy(pushedListQuery(r.Context(), res, lq, false)))
	}
	if err != nil {
		coreErr(w, err)
		return
	}
	if hasRecPolicies {
		allowed := make([]Row, 0, len(all))
		for _, row := range all {
			if p.canRecord(r.Context(), s, res, "read", row) {
				allowed = append(allowed, row)
			}
		}
		all = allowed
	}
	tabs := []map[string]any{}
	if len(customTabs) > 0 || res.TabField != "" {
		tabRows := make([]Row, 0, len(all))
		for _, row := range all {
			if matches(row, res, lq, true) {
				tabRows = append(tabRows, row)
			}
		}
		if len(customTabs) > 0 {
			tabs = buildCustomTabs(customTabs, tabRows, true)
		} else {
			tabs = schemaTabs(res, tabRows, true)
		}
	}
	filtered := make([]Row, 0, len(all))
	for _, row := range all {
		if activeCustomTab != nil {
			if matches(row, res, lq, true) && matchesTab(row, *activeCustomTab) {
				filtered = append(filtered, row)
			}
		} else if matches(row, res, lq, false) {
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
					row := rowOf(rec)
					if !p.canRecord(r.Context(), s, res, "read", row) {
						continue
					}
					rows = append(rows, row)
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
