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
	// Op is count, sum or avg.
	Op string `json:"op,omitempty"`
	// Field is the numeric field for sum and avg.
	Field string `json:"field,omitempty"`
	// GroupBy groups results by a field value.
	GroupBy string `json:"groupBy,omitempty"`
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

// Aggregator computes aggregations. The default implementation scans existing store queries;
// a fastygo/server aggregation API can replace it later through Panel.SetAggregator.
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

// scanAggregator aggregates records read through CoreService queries, after tenant and PII rules.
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
	if q.Op != "count" && q.Op != "sum" && q.Op != "avg" {
		return AggregateResult{}, fmt.Errorf("%w: unknown aggregation %q", domain.ErrValidation, q.Op)
	}
	filter := map[string]string{}
	for k, v := range q.Filters {
		if _, ok := res.Field(k); ok && k != res.TenantField {
			filter[k] = v
		}
	}
	piiOK := p.Can(ctx, s.Role, res.Key(), "pii")
	if q.Field != "" && (q.Op == "sum" || q.Op == "avg") {
		if f, ok := res.Field(q.Field); ok && isMoneyField(f) && f.CurrencyField != "" && q.GroupBy != f.CurrencyField {
			return AggregateResult{}, fmt.Errorf("%w: %s of money field %s must group by %s so currencies are not mixed", domain.ErrValidation, q.Op, f.Name, f.CurrencyField)
		}
	}
	money := false
	if f, ok := res.Field(q.Field); ok && isMoneyField(f) && (q.Op == "sum" || q.Op == "avg") {
		money = true
	}
	rows, err := p.queryAllPushed(ctx, s, res, filter)
	if err != nil {
		return AggregateResult{}, err
	}
	out := AggregateResult{Op: q.Op}
	type acc struct {
		count int
		sum   float64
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
					// Same rule as reading records: PII is removed, so every such row falls in one masked group.
					key = maskedGroupKey
				}
			}
		}
		v := 0.0
		if q.Field != "" {
			if f, ok := res.Field(q.Field); ok && f.PII && !p.Can(ctx, s.Role, res.Key(), "pii") {
				continue
			}
			v, _ = num(row.Data[q.Field])
		}
		total.count++
		total.sum += v
		if q.GroupBy != "" || q.TimeField != "" {
			g := groups[key]
			if g == nil {
				g = &acc{}
				groups[key] = g
				order = append(order, key)
			}
			g.count++
			g.sum += v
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
				// Money is stored in minor units; round half to even.
				return math.RoundToEven(avg)
			}
			return avg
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
			// The overall value would mix currencies; clients use the per-currency buckets.
			out.Value = 0
		}
	}
	sort.Strings(order)
	for _, k := range order {
		if q.MinGroupSize > 1 && groups[k].count < q.MinGroupSize {
			continue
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
