package panel

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

// exclusiveRangeUpper converts an inclusive upper bound from the panel UI/API
// into an exclusive upper bound for fastygo/server's Range predicate.
func exclusiveRangeUpper(to string) string {
	to = strings.TrimSpace(to)
	if to == "" {
		return ""
	}
	// Pure ISO date YYYY-MM-DD -> next day YYYY-MM-DD so the whole day is included.
	if len(to) == 10 {
		if t, err := time.Parse("2006-01-02", to); err == nil {
			return t.AddDate(0, 0, 1).Format("2006-01-02")
		}
	}
	// RFC3339 datetime -> +1 second (or +1 minute if :00 without seconds).
	if t, err := time.Parse(time.RFC3339Nano, to); err == nil {
		return t.Add(time.Second).Format(time.RFC3339Nano)
	}
	if t, err := time.Parse("2006-01-02T15:04", to); err == nil {
		return t.Add(time.Minute).Format("2006-01-02T15:04")
	}
	if t, err := time.Parse("2006-01-02T15:04:05", to); err == nil {
		return t.Add(time.Second).Format("2006-01-02T15:04:05")
	}
	// Numeric upper bound -> smallest representable increment above f so <= to becomes < next.
	if f, err := strconv.ParseFloat(to, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		// Add a tiny epsilon scaled to the number (or nextafter) that survives decimal formatting.
		step := math.Max(1e-9, math.Abs(f)*1e-12)
		return strconv.FormatFloat(f+step, 'f', -1, 64)
	}
	return to + ""
}

// checkPIIFilters returns domain.ErrForbidden if any filter/predicate references a PII field
// and the caller does not have the pii grant on res.
func (p *Panel) checkPIIFilters(ctx context.Context, s meta.Session, res schema.Resource, lq listQuery) error {
	if p.Can(ctx, s.Role, res.Key(), "pii") {
		return nil
	}
	checkField := func(name string) error {
		if f, ok := res.Field(name); ok && f.PII {
			return fmt.Errorf("%w: filtering on PII field %q requires pii permission", domain.ErrForbidden, name)
		}
		return nil
	}
	for k := range lq.Filters {
		if err := checkField(k); err != nil {
			return err
		}
	}
	for k := range lq.Ranges {
		if err := checkField(k); err != nil {
			return err
		}
	}
	for _, pr := range lq.Predicates {
		if err := checkField(pr.Field); err != nil {
			return err
		}
	}
	return nil
}

// buildServerListQuery translates panel listQuery filters, ranges, and predicates into a fastygo/server ListQuery.
func buildServerListQuery(ctx context.Context, res schema.Resource, lq listQuery, includeTab bool) domain.ListQuery {
	var eqs []domain.Eq
	var preds []domain.Filter

	if res.TenantField != "" {
		eqs = append(eqs, domain.Eq{Field: res.TenantField, Value: activeTenantID(ctx)})
	}
	for k, v := range lq.Filters {
		if v == "" || k == res.TenantField {
			continue
		}
		if _, ok := res.Field(k); ok {
			eqs = append(eqs, domain.Eq{Field: k, Value: v})
		}
	}
	if includeTab && lq.Tab != "" && res.TabField != "" && res.TabField != res.TenantField {
		eqs = append(eqs, domain.Eq{Field: res.TabField, Value: lq.Tab})
	}
	for k, rg := range lq.Ranges {
		if k == res.TenantField {
			continue
		}
		if _, ok := res.Field(k); !ok {
			continue
		}
		if rg[0] == "" && rg[1] == "" {
			continue
		}
		f := domain.Filter{Op: "range", Field: k}
		if rg[0] != "" {
			from := rg[0]
			f.From = &from
		}
		if rg[1] != "" {
			to := exclusiveRangeUpper(rg[1])
			f.To = &to
		}
		preds = append(preds, f)
	}
	for _, pr := range lq.Predicates {
		if pr.Field == "" || pr.Field == res.TenantField {
			continue
		}
		if _, ok := res.Field(pr.Field); !ok {
			continue
		}
		if pr.Op == "" || pr.Op == "eq" {
			eqs = append(eqs, domain.Eq{Field: pr.Field, Value: pr.Value})
		} else {
			preds = append(preds, pr)
		}
	}
	return domain.ListQuery{
		Filters:    eqs,
		Predicates: preds,
	}
}

// queryAllServer streams all records matching the server-side ListQuery using StreamRecords.
func (p *Panel) queryAllServer(ctx context.Context, s meta.Session, res schema.Resource, sq domain.ListQuery) ([]Row, error) {
	out := []Row{}
	err := p.svc.StreamRecords(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, sq, func(rec domain.Record) error {
		if !recordInTenant(ctx, res, rec.Data) {
			return nil
		}
		row := rowOf(rec)
		row.Data = p.stripPII(ctx, s, res, row.Data)
		out = append(out, row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func parseCommaList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		v := strings.TrimSpace(part)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// parsePredicatesFromRequest parses operator filters from query parameters:
//   - filter.<field>.contains=<substr>
//   - filter.<field>.in=<a,b,c>
//   - filter.<field>.hasAny=<t1,t2> (or filter.<field>.tags=<t1,t2>)
//   - query=<JSON ListQuery parsed with domain.DecodeListQuery>
func parsePredicatesFromRequest(r *http.Request) ([]domain.Eq, []domain.Filter, error) {
	q := r.URL.Query()
	var eqs []domain.Eq
	var preds []domain.Filter

	if raw := strings.TrimSpace(q.Get("query")); raw != "" {
		dlq, err := domain.DecodeListQuery([]byte(raw))
		if err != nil {
			return nil, nil, err
		}
		eqs = append(eqs, dlq.Filters...)
		preds = append(preds, dlq.Predicates...)
	}

	for k, vs := range q {
		if len(vs) == 0 || vs[0] == "" {
			continue
		}
		f, ok := strings.CutPrefix(k, "filter.")
		if !ok {
			continue
		}
		if name, ok := strings.CutSuffix(f, ".contains"); ok && name != "" {
			preds = append(preds, domain.Filter{Op: "contains", Field: name, Value: vs[0]})
		} else if name, ok := strings.CutSuffix(f, ".in"); ok && name != "" {
			if vals := parseCommaList(vs[0]); len(vals) > 0 {
				preds = append(preds, domain.Filter{Op: "in", Field: name, Values: vals})
			}
		} else if name, ok := strings.CutSuffix(f, ".hasAny"); ok && name != "" {
			if vals := parseCommaList(vs[0]); len(vals) > 0 {
				preds = append(preds, domain.Filter{Op: "hasAny", Field: name, Values: vals})
			}
		} else if name, ok := strings.CutSuffix(f, ".tags"); ok && name != "" {
			if vals := parseCommaList(vs[0]); len(vals) > 0 {
				preds = append(preds, domain.Filter{Op: "hasAny", Field: name, Values: vals})
			}
		}
	}
	return eqs, preds, nil
}
