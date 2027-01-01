package panel

import (
	"context"

	"github.com/fastygo/server/pkg/domain"
)

// StoreAggregateSpec describes a SQL-level aggregation executed directly by
// fastygo/server's storage layer without loading rows into Go memory.
type StoreAggregateSpec struct {
	// Op is count, sum, avg, min, or max.
	Op string
	// Field is the numeric field for sum, avg, min, and max.
	Field string
	// GroupBy groups results by a field value.
	GroupBy string
	// GroupLimit caps the number of returned groups (0 = unlimited).
	GroupLimit int
	// TimeField and Interval (day, week, month) bucket by time.
	TimeField string
	Interval  string
	// Filters and Predicates are pushed straight into SQL WHERE (tenant + query + declarative policy).
	Filters    []domain.Eq
	Predicates []domain.Filter
	// MinGroupSize drops groups with fewer than MinGroupSize matching rows.
	MinGroupSize int
}

// StoreAggregateBucket is one bucket returned by a SQL StoreAggregator.
type StoreAggregateBucket struct {
	Key   string
	Count int
	Value float64
}

// StoreAggregateResult is the output of a SQL StoreAggregator.
type StoreAggregateResult struct {
	Count   int
	Value   float64
	Buckets []StoreAggregateBucket
}

// StoreAggregator executes aggregations directly in SQL storage.
// Core only invokes it when all active RecordPolicies for the session are
// declarative and fully pushable into WHERE; arbitrary Go-func policies
// always fall back to exact in-Go filtering.
type StoreAggregator interface {
	Aggregate(ctx context.Context, dataset, collection string, spec StoreAggregateSpec) (StoreAggregateResult, error)
}

// StoreTableQuery describes a SQL-level ORDER BY ... LIMIT table widget query.
type StoreTableQuery struct {
	Filters    []domain.Eq
	Predicates []domain.Filter
	OrderBy    string
	Desc       bool
	Limit      int
}

// StoreTableQuerier is an optional interface that a StoreAggregator may also
// implement to serve dashboard table widgets via SQL ORDER BY ... LIMIT.
type StoreTableQuerier interface {
	QueryTable(ctx context.Context, dataset, collection string, q StoreTableQuery) ([]domain.Record, error)
}

// SetStoreAggregator registers a SQL-backed StoreAggregator used by the default
// aggregator and dashboard table widgets whenever record policies are fully pushable.
func (p *Panel) SetStoreAggregator(sa StoreAggregator) {
	p.mu.Lock()
	p.storeAggregator = sa
	p.mu.Unlock()
}

func (p *Panel) getStoreAggregator() StoreAggregator {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.storeAggregator
}
