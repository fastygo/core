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
	// TimeField and Interval (day, week or month) build a time series. TimeField "createdAt" uses the record creation time.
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
// pushable declarative policies to StoreAggregator when registered, and falls
// back to exact in-Go filtering for non-pushable Go-func policies or when no
// SQL StoreAggregator is configured.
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

// scanAggregator aggregates records via SQL StoreAggregator when record policies
// are fully pushable, and falls back to exact in-Go filtering over queryAllPushed
// whenever an arbitrary Go-func RecordPolicy is active or no StoreAggregator is set.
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

	// Fast path: SQL StoreAggregator when every active policy is declarative and exact.
	// Arbitrary Go-func policies (pushable == false) NEVER bypass in-Go filtering.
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
	if sa := p.getStoreAggregator(); sa != nil && pushable && exact && !piiFieldBlocked && !piiGroupBlocked {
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

	rows, err := p.queryAllPushed(ctx, s, res, filter)
	if err != nil {
		return AggregateResult{}, err
	}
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
	for _, row := range rows {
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
				continue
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
				continue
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
