package panel

import (
	"context"
	"math"
	"sort"
	"time"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

// timeAggregate computes createdAt trends in SQL. Buckets are UTC and use the
// same keys as the streaming aggregator. It returns false when the caller must
// fall back to streaming.
func (p *Panel) timeAggregate(ctx context.Context, s meta.Session, res schema.Resource, q AggregateQuery, where *domain.Filter, money bool) (AggregateResult, bool) {
	bucket := domain.BucketDay
	switch q.Interval {
	case domain.BucketWeek:
		bucket = domain.BucketWeek
	case domain.BucketMonth:
		bucket = domain.BucketMonth
	}
	const alias = "bucket"
	metrics := []domain.AggregateMetric{{Alias: "cnt", Op: domain.AggCount}}
	switch q.Op {
	case "count":
	case "avg":
		metrics = append(metrics, domain.AggregateMetric{Alias: "val", Op: domain.AggSum, Field: q.Field})
	default:
		metrics = append(metrics, domain.AggregateMetric{Alias: "val", Op: q.Op, Field: q.Field})
	}
	if q.Op == "min" || q.Op == "max" {
		metrics = append(metrics, domain.AggregateMetric{Alias: "num", Op: domain.AggCount, Field: q.Field})
	}

	// Streaming ignores records without a creation time.
	zero := time.Time{}.Format(time.RFC3339Nano)
	nonzero := domain.FilterNe(domain.SystemFieldCreatedAt, zero)
	combine := func(extra ...domain.Filter) *domain.Filter {
		var parts []domain.Filter
		if where != nil {
			parts = append(parts, *where)
		}
		parts = append(parts, nonzero)
		parts = append(parts, extra...)
		f := domain.FilterAnd(parts...)
		return &f
	}
	spec := domain.AggregateSpec{
		Where:   combine(),
		Groups:  []domain.AggregateGroup{{Field: domain.SystemFieldCreatedAt, Bucket: bucket, Alias: alias}},
		Metrics: metrics,
		OrderBy: []domain.AggregateSort{{Field: alias}},
		Limit:   domain.MaxAggregateGroupLimit,
	}

	out := AggregateResult{Op: q.Op}
	var all []AggregateBucket
	totalSum := 0.0
	hasExt := false
	extVal := 0.0
	for {
		sr, err := p.svc.Aggregate(ctx, p.Principal(ctx, s), res.Dataset, res.Collection, spec)
		if err != nil {
			return AggregateResult{}, false
		}
		var last time.Time
		for _, row := range sr.Rows {
			ts, err := time.Parse(time.RFC3339Nano, str(row.Group[alias]))
			if err != nil {
				return AggregateResult{}, false
			}
			last = ts.UTC()
			cnt := asIntCount(row.Metrics["cnt"])
			val := float64(cnt)
			if q.Op != "count" {
				val, _ = asFloatVal(row.Metrics["val"])
			}
			out.Count += cnt
			switch q.Op {
			case "sum":
				totalSum += val
			case "avg":
				totalSum += val
				if cnt > 0 {
					val /= float64(cnt)
				}
			case "min", "max":
				_, present := asFloatVal(row.Metrics["val"])
				if !present {
					val = 0
				} else if asIntCount(row.Metrics["num"]) < cnt {
					if q.Op == "min" {
						val = min(val, 0)
					} else {
						val = max(val, 0)
					}
				}
				if !hasExt || (q.Op == "min" && val < extVal) || (q.Op == "max" && val > extVal) {
					extVal = val
					hasExt = true
				}
			}
			if money && q.Op == "avg" {
				val = roundMoney(val)
			}
			all = append(all, AggregateBucket{Key: bucketKey(last, q.Interval), Count: cnt, Value: val})
		}
		if len(sr.Rows) < domain.MaxAggregateGroupLimit {
			break
		}
		var next time.Time
		switch bucket {
		case domain.BucketWeek:
			next = last.AddDate(0, 0, 7)
		case domain.BucketMonth:
			next = last.AddDate(0, 1, 0)
		default:
			next = last.AddDate(0, 0, 1)
		}
		from := next.Format(time.RFC3339Nano)
		spec.Where = combine(domain.FilterGte(domain.SystemFieldCreatedAt, from))
	}
	switch q.Op {
	case "count":
		out.Value = float64(out.Count)
	case "sum":
		out.Value = totalSum
	case "avg":
		if out.Count > 0 {
			out.Value = totalSum / float64(out.Count)
			if money {
				out.Value = roundMoney(out.Value)
			}
		}
	case "min", "max":
		if hasExt {
			out.Value = extVal
		}
	}
	if f, ok := res.Field(q.Field); ok && isMoneyField(f) && f.CurrencyField != "" && q.GroupBy == f.CurrencyField && (q.Op == "sum" || q.Op == "avg") && len(all) > 1 {
		out.Value = 0
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Key < all[j].Key })
	for _, b := range all {
		if q.MinGroupSize > 1 && b.Count < q.MinGroupSize {
			continue
		}
		if q.GroupLimit > 0 && len(out.Buckets) >= q.GroupLimit {
			break
		}
		out.Buckets = append(out.Buckets, b)
	}
	return out, true
}

func roundMoney(v float64) float64 { return math.RoundToEven(v) }
