package panel

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

// AggregateQuery describes a tenant- and permission-scoped aggregation.
type AggregateQuery struct {
	Dataset    string `json:"-"`
	Collection string `json:"-"`
	// Op is count, sum, avg, min, or max.
	Op string `json:"op,omitempty"`
	// Field is the numeric field for sum, avg, min, and max.
	Field string `json:"field,omitempty"`
	// GroupBy groups results by a field value.
	GroupBy string `json:"groupBy,omitempty"`
	// GroupLimit caps the number of returned groups (0 = unlimited).
	GroupLimit int `json:"groupLimit,omitempty"`
	// TimeField and Interval (day, week or month) build a UTC time series. TimeField "createdAt" uses the record creation time.
	// Other TimeField values read record data. Weeks are ISO weeks starting on Monday; unknown intervals default to day.
	TimeField string `json:"timeField,omitempty"`
	Interval  string `json:"interval,omitempty"`
	// Filters are exact equality filters.
	Filters map[string]string `json:"-"`
	// MinGroupSize hides groups and time buckets with fewer records. 0 keeps every group.
	MinGroupSize int `json:"-"`
}

// AggregateBucket is one group or time bucket.
type AggregateBucket struct {
	Key   string  `json:"key"`
	Count int     `json:"count"`
	Value float64 `json:"value"`
}

// AggregateResult is the aggregation output.
type AggregateResult struct {
	Op      string            `json:"op"`
	Count   int               `json:"count"`
	Value   float64           `json:"value"`
	Buckets []AggregateBucket `json:"buckets,omitempty"`
}

// Aggregator computes aggregations. The default implementation routes fully
// pushable declarative policies to SQL aggregation (StoreAggregator or
// fastygo/server CoreService.Aggregate) without loading rows into Go memory,
// and falls back to exact streaming in-Go filtering for non-pushable Go-func
// policies or custom data time fields.
type Aggregator interface {
	Aggregate(ctx context.Context, p *Panel, s meta.Session, q AggregateQuery) (AggregateResult, error)
}

// TableAggregator is an optional interface that an Aggregator registered via
// Panel.SetAggregator may implement to serve dashboard table widgets directly.
type TableAggregator interface {
	QueryTable(ctx context.Context, p *Panel, s meta.Session, res schema.Resource, limit int) ([]Row, error)
}

// SetAggregator replaces the aggregation implementation.
func (p *Panel) SetAggregator(a Aggregator) {
	if a != nil {
		p.aggregator = a
	}
}

func buildWhereFilter(eqs []domain.Eq, preds []domain.Filter) *domain.Filter {
	var all []domain.Filter
	for _, eq := range eqs {
		all = append(all, domain.FilterEq(eq.Field, eq.Value))
	}
	all = append(all, preds...)
	if len(all) == 0 {
		return nil
	}
	if len(all) == 1 {
		f := all[0]
		return &f
	}
	f := domain.FilterAnd(all...)
	return &f
}

func asIntCount(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	default:
		n, _ := num(v)
		return int(n)
	}
}

func asFloatVal(v any) (float64, bool) {
	if v == nil {
		return 0, false
	}
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	default:
		return num(v)
	}
}

// scanAggregator routes pushable declarative policies to SQL aggregation
// (StoreAggregator or fastygo/server CoreService.Aggregate) and falls back to
// streaming in-Go filtering for non-pushable Go-func policies or custom data time fields.
type scanAggregator struct{}

func (scanAggregator) Aggregate(ctx context.Context, p *Panel, s meta.Session, q AggregateQuery) (AggregateResult, error) {
	res, err := p.Resource(ctx, q.Dataset, q.Collection)
	if err != nil {
		return AggregateResult{}, err
	}
	if !p.Can(ctx, s.Role, res.Key(), "read") {
		return AggregateResult{}, fmt.Errorf("%w: cannot read %s", domain.ErrForbidden, res.Key())
	}
	if q.Op == "" {
		q.Op = "count"
	}
	switch q.Op {
	case "count", "sum", "avg", "min", "max":
	default:
		return AggregateResult{}, fmt.Errorf("%w: unknown aggregation %q", domain.ErrValidation, q.Op)
	}
	filter := map[string]string{}
	for k, v := range q.Filters {
		if _, ok := res.Field(k); ok && k != res.TenantField {
			filter[k] = v
		}
	}
	piiOK := p.Can(ctx, s.Role, res.Key(), "pii")
	if q.Field != "" && (q.Op == "sum" || q.Op == "avg" || q.Op == "min" || q.Op == "max") {
		if f, ok := res.Field(q.Field); ok && isMoneyField(f) && f.CurrencyField != "" && q.GroupBy != f.CurrencyField {
			return AggregateResult{}, fmt.Errorf("%w: %s of money field %s must group by %s so currencies are not mixed", domain.ErrValidation, q.Op, f.Name, f.CurrencyField)
		}
	}
	money := false
	if f, ok := res.Field(q.Field); ok && isMoneyField(f) && (q.Op == "sum" || q.Op == "avg") {
		money = true
	}

	// Resolve declarative record policy first.
	pf, pushable := p.ResolveRecordPolicy(ctx, s, res, "read")
	polEqs, polPreds, denied, exact := pf.ToStorageFiltersForResource(res)
	if denied {
		return AggregateResult{Op: q.Op}, nil
	}

	piiFieldBlocked := false
	if q.Field != "" && !piiOK {
		if f, ok := res.Field(q.Field); ok && f.PII {
			piiFieldBlocked = true
		}
	}
	piiGroupBlocked := false
	if q.GroupBy != "" && !piiOK {
		if f, ok := res.Field(q.GroupBy); ok && f.PII {
			piiGroupBlocked = true
		}
	}

	// Build combined WHERE filters (tenant + query filters + declarative policy).
	var eqs []domain.Eq
	if res.TenantField != "" {
		eqs = append(eqs, domain.Eq{Field: res.TenantField, Value: activeTenantID(ctx)})
	}
	for k, v := range filter {
		if v != "" {
			eqs = append(eqs, domain.Eq{Field: k, Value: v})
		}
	}
	eqs = append(eqs, polEqs...)

	// Fast path 1: explicit custom StoreAggregator when policy is pushable and exact.
	if sa := p.getStoreAggregator(); sa != nil && pushable && exact && !piiFieldBlocked && !piiGroupBlocked && !hasSystemTimeEq(eqs) && !(q.TimeField == "" && domain.IsSystemTimeField(q.GroupBy)) {
		sr, err := sa.Aggregate(ctx, res.Dataset, res.Collection, StoreAggregateSpec{
			Op:           q.Op,
			Field:        q.Field,
			GroupBy:      q.GroupBy,
			GroupLimit:   q.GroupLimit,
			TimeField:    q.TimeField,
			Interval:     q.Interval,
			Filters:      eqs,
			Predicates:   polPreds,
			MinGroupSize: q.MinGroupSize,
		})
		if err != nil {
			return AggregateResult{}, err
		}
		out := AggregateResult{
			Op:    q.Op,
			Count: sr.Count,
			Value: sr.Value,
		}
		if money && q.Op == "avg" {
			out.Value = math.RoundToEven(out.Value)
		}
		for _, b := range sr.Buckets {
			if q.MinGroupSize > 1 && b.Count < q.MinGroupSize {
				continue
			}
			val := b.Value
			if money && q.Op == "avg" {
				val = math.RoundToEven(val)
			}
			out.Buckets = append(out.Buckets, AggregateBucket{Key: b.Key, Count: b.Count, Value: val})
		}
		if f, ok := res.Field(q.Field); ok && isMoneyField(f) && f.CurrencyField != "" && q.GroupBy == f.CurrencyField && (q.Op == "sum" || q.Op == "avg") && len(out.Buckets) > 1 {
			out.Value = 0
		}
		return out, nil
	}

	// Panel filters and policies always refer to record data. Server predicates
	// on createdAt/updatedAt refer to system columns, so stream these queries.
	dataTimestampEq := hasSystemTimeEq(eqs)

	if q.TimeField == domain.SystemFieldCreatedAt && pushable && exact && !piiFieldBlocked && !dataTimestampEq {
		metricOK := true
		if q.Op != "count" {
			_, metricOK = res.Field(q.Field)
		}
		if metricOK {
			if out, ok := p.timeAggregate(ctx, s, res, q, buildWhereFilter(eqs, polPreds), money); ok {
				return out, nil
			}
		}
	}

	// Fast path 2: fastygo/server SQL-pushed CoreService.Aggregate (no rows in memory).
	// Used whenever policy is declarative+exact, no PII masking override is needed, and
	// the query is not a time-bucketed trend.
	canSQLAgg := pushable && exact && !piiFieldBlocked && !piiGroupBlocked && q.TimeField == "" && !dataTimestampEq && !domain.IsSystemTimeField(q.GroupBy)
	if canSQLAgg && q.GroupBy != "" {
		if _, ok := res.Field(q.GroupBy); !ok {
			canSQLAgg = false
		}
	}
	if canSQLAgg && q.Op != "count" {
		if _, ok := res.Field(q.Field); !ok {
			canSQLAgg = false
		}
	}
	if canSQLAgg {
		metrics := []domain.AggregateMetric{
			{Alias: "cnt", Op: domain.AggCount},
		}
		if q.Op != "count" {
			metrics = append(metrics, domain.AggregateMetric{Alias: "val", Op: q.Op, Field: q.Field})
		}
		if q.Op == "avg" && q.GroupBy != "" {
			metrics = append(metrics, domain.AggregateMetric{Alias: "sum", Op: domain.AggSum, Field: q.Field})
		}
		spec := domain.AggregateSpec{
			Where:   buildWhereFilter(eqs, polPreds),
			Metrics: metrics,
		}
		if q.GroupBy != "" {
			spec.GroupBy = []string{q.GroupBy}
			spec.OrderBy = []domain.AggregateSort{{Field: q.GroupBy}}
			if q.GroupLimit > 0 {
				spec.Limit = q.GroupLimit
			}
		}
		if sr, err := p.svc.Aggregate(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, spec); err == nil {
			out := AggregateResult{Op: q.Op}
			if q.GroupBy == "" {
				if len(sr.Rows) > 0 {
					r0 := sr.Rows[0]
					out.Count = asIntCount(r0.Metrics["cnt"])
					if q.Op == "count" {
						out.Value = float64(out.Count)
					} else if v, ok := asFloatVal(r0.Metrics["val"]); ok {
						if money && q.Op == "avg" {
							v = math.RoundToEven(v)
						}
						out.Value = v
					}
				}
				return out, nil
			}
			totalCount := 0
			totalSum := 0.0
			hasExt := false
			extVal := 0.0
			for _, row := range sr.Rows {
				key := str(row.Group[q.GroupBy])
				cnt := asIntCount(row.Metrics["cnt"])
				val := float64(cnt)
				if q.Op != "count" {
					if v, ok := asFloatVal(row.Metrics["val"]); ok {
						val = v
					} else {
						val = 0
					}
				}
				totalCount += cnt
				switch q.Op {
				case "sum":
					totalSum += val
				case "avg":
					if sVal, ok := asFloatVal(row.Metrics["sum"]); ok {
						totalSum += sVal
					}
				case "min":
					if !hasExt || val < extVal {
						extVal = val
						hasExt = true
					}
				case "max":
					if !hasExt || val > extVal {
						extVal = val
						hasExt = true
					}
				}
				if q.MinGroupSize > 1 && cnt < q.MinGroupSize {
					continue
				}
				bVal := val
				if money && q.Op == "avg" {
					bVal = math.RoundToEven(bVal)
				}
				out.Buckets = append(out.Buckets, AggregateBucket{Key: key, Count: cnt, Value: bVal})
			}
			sort.Slice(out.Buckets, func(i, j int) bool { return out.Buckets[i].Key < out.Buckets[j].Key })
			out.Count = totalCount
			switch q.Op {
			case "count":
				out.Value = float64(totalCount)
			case "sum":
				out.Value = totalSum
			case "avg":
				if totalCount > 0 {
					avg := totalSum / float64(totalCount)
					if money {
						avg = math.RoundToEven(avg)
					}
					out.Value = avg
				}
			case "min", "max":
				if hasExt {
					out.Value = extVal
				}
			}
			if f, ok := res.Field(q.Field); ok && isMoneyField(f) && f.CurrencyField != "" && q.GroupBy == f.CurrencyField && (q.Op == "sum" || q.Op == "avg") && len(out.Buckets) > 1 {
				out.Value = 0
			}
			return out, nil
		}
	}

	// Fallback: exact streaming in-Go aggregation (used for non-pushable Go-func policies,
	// custom data time fields, or PII-masked group/field projections).
	out := AggregateResult{Op: q.Op}
	type acc struct {
		count  int
		sum    float64
		min    float64
		max    float64
		hasNum bool
	}
	addVal := func(a *acc, v float64) {
		a.count++
		a.sum += v
		if !a.hasNum {
			a.min = v
			a.max = v
			a.hasNum = true
		} else {
			if v < a.min {
				a.min = v
			}
			if v > a.max {
				a.max = v
			}
		}
	}
	groups := map[string]*acc{}
	var order []string
	total := &acc{}
	err = p.streamPushed(ctx, s, res, filter, func(row Row) error {
		key := ""
		switch {
		case q.TimeField != "":
			var ts time.Time
			if q.TimeField == "createdAt" {
				ts = row.CreatedAt
			} else if raw := str(row.Data[q.TimeField]); raw != "" {
				ts = parseTime(raw)
			}
			if ts.IsZero() {
				return nil
			}
			key = bucketKey(ts.UTC(), q.Interval)
		case q.GroupBy != "":
			key = str(row.Data[q.GroupBy])
			if !piiOK {
				if f, ok := res.Field(q.GroupBy); ok && f.PII {
					key = maskedGroupKey
				}
			}
		}
		v := 0.0
		if q.Field != "" {
			if piiFieldBlocked {
				return nil
			}
			v, _ = num(row.Data[q.Field])
		}
		addVal(total, v)
		if q.GroupBy != "" || q.TimeField != "" {
			g := groups[key]
			if g == nil {
				g = &acc{}
				groups[key] = g
				order = append(order, key)
			}
			addVal(g, v)
		}
		return nil
	})
	if err != nil {
		return AggregateResult{}, err
	}
	value := func(a *acc) float64 {
		switch q.Op {
		case "sum":
			return a.sum
		case "avg":
			if a.count == 0 {
				return 0
			}
			avg := a.sum / float64(a.count)
			if money {
				return math.RoundToEven(avg)
			}
			return avg
		case "min":
			if !a.hasNum {
				return 0
			}
			return a.min
		case "max":
			if !a.hasNum {
				return 0
			}
			return a.max
		}
		return float64(a.count)
	}
	out.Count = total.count
	out.Value = value(total)
	if f, ok := res.Field(q.Field); ok && isMoneyField(f) && f.CurrencyField != "" && q.GroupBy == f.CurrencyField && (q.Op == "sum" || q.Op == "avg") {
		currencies := map[string]bool{}
		for _, k := range order {
			currencies[k] = true
		}
		if len(currencies) > 1 {
			out.Value = 0
		}
	}
	sort.Strings(order)
	for _, k := range order {
		if q.MinGroupSize > 1 && groups[k].count < q.MinGroupSize {
			continue
		}
		if q.GroupLimit > 0 && len(out.Buckets) >= q.GroupLimit {
			break
		}
		out.Buckets = append(out.Buckets, AggregateBucket{Key: k, Count: groups[k].count, Value: value(groups[k])})
	}
	return out, nil
}

func parseTime(raw string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t
		}
	}
	return time.Time{}
}

func bucketKey(t time.Time, interval string) string {
	switch interval {
	case "month":
		return t.Format("2006-01")
	case "week":
		y, w := t.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", y, w)
	}
	return t.Format("2006-01-02")
}

const maskedGroupKey = "***"

func isMoneyField(f schema.Field) bool {
	return f.Type == "money" || f.Format == "money" || f.Column == "money"
}
