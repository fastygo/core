package panel

import (
	"context"
	"strings"

	"github.com/fastygo/server/pkg/domain"

	"github.com/fastygo/core/meta"
	"github.com/fastygo/core/schema"
)

// PolicyFilterOp identifies a declarative record-policy filter node.
type PolicyFilterOp string

const (
	PolicyAllowAll PolicyFilterOp = "allow_all"
	PolicyDenyAll  PolicyFilterOp = "deny_all"
	PolicyEq       PolicyFilterOp = "eq"
	PolicyNeq      PolicyFilterOp = "neq"
	PolicyIn       PolicyFilterOp = "in"
	PolicyAnd      PolicyFilterOp = "and"
	PolicyOr       PolicyFilterOp = "or"
)

// PolicyFilter is a declarative record visibility predicate that core can both
// evaluate in Go (for single-record CRUD/search checks) and translate into
// storage WHERE filters for list queries and SQL aggregations.
type PolicyFilter struct {
	Op       PolicyFilterOp
	Field    string
	Value    string
	Values   []string
	Children []PolicyFilter
}

// AllowAll permits every record in the collection without extra WHERE clauses.
func AllowAll() PolicyFilter { return PolicyFilter{Op: PolicyAllowAll} }

// DenyAll denies every record in the collection and short-circuits queries to 0 rows.
func DenyAll() PolicyFilter { return PolicyFilter{Op: PolicyDenyAll} }

// FieldEq requires row.Data[field] == value.
func FieldEq(field, value string) PolicyFilter {
	return PolicyFilter{Op: PolicyEq, Field: field, Value: value}
}

// FieldNeq requires row.Data[field] != value.
func FieldNeq(field, value string) PolicyFilter {
	return PolicyFilter{Op: PolicyNeq, Field: field, Value: value}
}

// FieldIn requires row.Data[field] to match one of values. Empty values denies all.
func FieldIn(field string, values ...string) PolicyFilter {
	seen := make(map[string]bool, len(values))
	uniq := make([]string, 0, len(values))
	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		uniq = append(uniq, v)
	}
	if len(uniq) == 0 {
		return DenyAll()
	}
	if len(uniq) == 1 {
		return FieldEq(field, uniq[0])
	}
	return PolicyFilter{Op: PolicyIn, Field: field, Values: uniq}
}

// AllOf combines filters with logical AND, flattening nested AllOf nodes,
// dropping AllowAll, and short-circuiting on DenyAll.
func AllOf(filters ...PolicyFilter) PolicyFilter {
	flat := make([]PolicyFilter, 0, len(filters))
	for _, f := range filters {
		switch f.Op {
		case "", PolicyAllowAll:
			continue
		case PolicyDenyAll:
			return DenyAll()
		case PolicyAnd:
			for _, c := range f.Children {
				if c.Op == PolicyDenyAll {
					return DenyAll()
				}
				if c.Op != "" && c.Op != PolicyAllowAll {
					flat = append(flat, c)
				}
			}
		default:
			flat = append(flat, f)
		}
	}
	if len(flat) == 0 {
		return AllowAll()
	}
	if len(flat) == 1 {
		return flat[0]
	}
	return PolicyFilter{Op: PolicyAnd, Children: flat}
}

// AnyOf combines filters with logical OR, flattening nested AnyOf nodes,
// dropping DenyAll, and short-circuiting on AllowAll.
func AnyOf(filters ...PolicyFilter) PolicyFilter {
	flat := make([]PolicyFilter, 0, len(filters))
	for _, f := range filters {
		switch f.Op {
		case PolicyAllowAll:
			return AllowAll()
		case "", PolicyDenyAll:
			continue
		case PolicyOr:
			for _, c := range f.Children {
				if c.Op == PolicyAllowAll {
					return AllowAll()
				}
				if c.Op != "" && c.Op != PolicyDenyAll {
					flat = append(flat, c)
				}
			}
		default:
			flat = append(flat, f)
		}
	}
	if len(flat) == 0 {
		return DenyAll()
	}
	if len(flat) == 1 {
		return flat[0]
	}
	return PolicyFilter{Op: PolicyOr, Children: flat}
}

// Matches evaluates the declarative filter against a record in Go.
func (f PolicyFilter) Matches(row Row) bool {
	switch f.Op {
	case "", PolicyAllowAll:
		return true
	case PolicyDenyAll:
		return false
	case PolicyEq:
		return str(row.Data[f.Field]) == f.Value
	case PolicyNeq:
		return str(row.Data[f.Field]) != f.Value
	case PolicyIn:
		got := str(row.Data[f.Field])
		for _, v := range f.Values {
			if got == v {
				return true
			}
		}
		return false
	case PolicyAnd:
		for _, c := range f.Children {
			if !c.Matches(row) {
				return false
			}
		}
		return true
	case PolicyOr:
		for _, c := range f.Children {
			if c.Matches(row) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// ToStorageFilters translates a PolicyFilter into fastygo/server ListQuery
// filters (Eq and Filter predicates).
//
// denied is true when the filter is unsatisfiable (0 rows possible).
// exact is true when the returned storage filters express the entire PolicyFilter
// with no residual in-Go filtering needed. When exact is false, the returned
// filters still narrow storage reads (e.g. sibling AND clauses), and callers
// must still apply Matches(row) in Go.
func (f PolicyFilter) ToStorageFilters() (eqs []domain.Eq, preds []domain.Filter, denied bool, exact bool) {
	if domain.IsSystemTimeField(f.Field) && f.Op == PolicyIn && len(f.Values) > 1 {
		return nil, nil, false, false
	}
	switch f.Op {
	case "", PolicyAllowAll:
		return nil, nil, false, true
	case PolicyDenyAll:
		return nil, nil, true, true
	case PolicyEq:
		if f.Field == "" {
			return nil, nil, true, true
		}
		return []domain.Eq{{Field: f.Field, Value: f.Value}}, nil, false, true
	case PolicyIn:
		if f.Field == "" || len(f.Values) == 0 {
			return nil, nil, true, true
		}
		if len(f.Values) == 1 {
			return []domain.Eq{{Field: f.Field, Value: f.Values[0]}}, nil, false, true
		}
		vals := append([]string(nil), f.Values...)
		return nil, []domain.Filter{{Op: "in", Field: f.Field, Values: vals}}, false, true
	case PolicyAnd:
		allExact := true
		for _, c := range f.Children {
			ce, cp, cd, cx := c.ToStorageFilters()
			if cd {
				return nil, nil, true, true
			}
			eqs = append(eqs, ce...)
			preds = append(preds, cp...)
			if !cx {
				allExact = false
			}
		}
		return eqs, preds, false, allExact
	case PolicyNeq, PolicyOr:
		return nil, nil, false, false
	default:
		return nil, nil, true, true
	}
}

// RecordPredicate resolves a declarative PolicyFilter for a given session and operation.
type RecordPredicate func(ctx context.Context, s meta.Session, op string) PolicyFilter

// AddRecordPredicate registers a declarative, pushdown-capable per-record policy.
// Unlike AddRecordPolicy (arbitrary Go functions, which are marked non-pushable),
// policies registered via AddRecordPredicate can be translated into storage WHERE
// filters for list queries and SQL aggregations.
func (p *Panel) AddRecordPredicate(dataset, collection string, pred RecordPredicate) {
	if pred == nil {
		return
	}
	p.mu.Lock()
	p.recordPolicies = append(p.recordPolicies, recordPolicyEntry{
		dataset:    dataset,
		collection: collection,
		pred:       pred,
	})
	p.mu.Unlock()
}

// ResolveRecordPolicy resolves all registered policies for (res, op) under session s.
// pushable is true only when every matching policy is declarative (no arbitrary
// Go-function AddRecordPolicy entries apply). Admins always receive (AllowAll(), true).
func (p *Panel) ResolveRecordPolicy(ctx context.Context, s meta.Session, res schema.Resource, op string) (filter PolicyFilter, pushable bool) {
	if hasRole(s.Role, "admin") {
		return AllowAll(), true
	}
	p.mu.Lock()
	entries := append([]recordPolicyEntry(nil), p.recordPolicies...)
	p.mu.Unlock()

	pushable = true
	var filters []PolicyFilter
	for _, rp := range entries {
		if (rp.dataset == "" || rp.dataset == res.Dataset) && (rp.collection == "" || rp.collection == res.Collection) {
			if rp.pred != nil {
				filters = append(filters, rp.pred(ctx, s, op))
			} else if rp.fn != nil {
				pushable = false
			}
		}
	}
	if len(filters) == 0 {
		return AllowAll(), pushable
	}
	return AllOf(filters...), pushable
}

// PolicyFieldEqualsUser returns a declarative RecordPredicate matching field
// against the current session's Username or Email.
func PolicyFieldEqualsUser(field string) RecordPredicate {
	return func(_ context.Context, s meta.Session, _ string) PolicyFilter {
		var vals []string
		if u := strings.TrimSpace(s.Username); u != "" {
			vals = append(vals, u)
		}
		if e := strings.TrimSpace(s.Email); e != "" {
			vals = append(vals, e)
		}
		return FieldIn(field, vals...)
	}
}

// PolicyFieldInGroups returns a declarative RecordPredicate matching field
// against the groups returned for session s.
func PolicyFieldInGroups(field string, groupsFn func(s meta.Session) []string) RecordPredicate {
	return func(_ context.Context, s meta.Session, _ string) PolicyFilter {
		if groupsFn == nil {
			return DenyAll()
		}
		return FieldIn(field, groupsFn(s)...)
	}
}

// PolicyOwnerOrAssignee returns a declarative RecordPredicate allowing records
// where either ownerField or assigneeField matches the current session user.
func PolicyOwnerOrAssignee(ownerField, assigneeField string) RecordPredicate {
	ownerPred := PolicyFieldEqualsUser(ownerField)
	assigneePred := PolicyFieldEqualsUser(assigneeField)
	return func(ctx context.Context, s meta.Session, op string) PolicyFilter {
		return AnyOf(ownerPred(ctx, s, op), assigneePred(ctx, s, op))
	}
}

// toDomainFilter translates a PolicyFilter into a single domain.Filter boolean tree
// when every referenced field is declared on res.
func (f PolicyFilter) toDomainFilter(res schema.Resource) (df domain.Filter, ok bool, denied bool) {
	// Policies evaluate record data; server predicates with these names evaluate system columns.
	switch f.Op {
	case PolicyEq, PolicyNeq, PolicyIn:
		if domain.IsSystemTimeField(f.Field) && !(f.Op == PolicyIn && len(f.Values) == 0) {
			return domain.Filter{}, false, false
		}
	}
	switch f.Op {
	case "", PolicyAllowAll:
		return domain.Filter{}, false, false
	case PolicyDenyAll:
		return domain.Filter{}, false, true
	case PolicyEq:
		if f.Field == "" {
			return domain.Filter{}, false, true
		}
		if _, exists := res.Field(f.Field); !exists {
			return domain.Filter{}, false, false
		}
		return domain.FilterEq(f.Field, f.Value), true, false
	case PolicyNeq:
		if f.Field == "" {
			return domain.Filter{}, false, true
		}
		if _, exists := res.Field(f.Field); !exists {
			return domain.Filter{}, false, false
		}
		// Match both missing/NULL fields and values unequal to f.Value (mirrors Matches in Go).
		return domain.FilterOr(domain.FilterIsNull(f.Field), domain.FilterNe(f.Field, f.Value)), true, false
	case PolicyIn:
		if f.Field == "" || len(f.Values) == 0 {
			return domain.Filter{}, false, true
		}
		if _, exists := res.Field(f.Field); !exists {
			return domain.Filter{}, false, false
		}
		if len(f.Values) == 1 {
			return domain.FilterEq(f.Field, f.Values[0]), true, false
		}
		vals := append([]string(nil), f.Values...)
		return domain.FilterIn(f.Field, vals...), true, false
	case PolicyAnd:
		var children []domain.Filter
		for _, c := range f.Children {
			cf, cok, cden := c.toDomainFilter(res)
			if cden {
				return domain.Filter{}, false, true
			}
			if !cok {
				return domain.Filter{}, false, false
			}
			children = append(children, cf)
		}
		if len(children) == 0 {
			return domain.Filter{}, false, false
		}
		if len(children) == 1 {
			return children[0], true, false
		}
		return domain.FilterAnd(children...), true, false
	case PolicyOr:
		var children []domain.Filter
		for _, c := range f.Children {
			if c.Op == PolicyAllowAll {
				return domain.Filter{}, false, false
			}
			cf, cok, cden := c.toDomainFilter(res)
			if cden {
				continue
			}
			if !cok {
				return domain.Filter{}, false, false
			}
			children = append(children, cf)
		}
		if len(children) == 0 {
			return domain.Filter{}, false, true
		}
		if len(children) == 1 {
			return children[0], true, false
		}
		return domain.FilterOr(children...), true, false
	default:
		return domain.Filter{}, false, true
	}
}

// ToStorageFiltersForResource translates f into storage WHERE filters (Eq and
// arbitrary boolean domain.Filter trees including AND, OR, NE, IS NULL, IN),
// only pushing fields declared on res so ad-hoc JSON fields never cause 422 errors.
// Any undeclared field marks exact=false so callers still enforce Matches(row) in Go.
func (f PolicyFilter) ToStorageFiltersForResource(res schema.Resource) (eqs []domain.Eq, preds []domain.Filter, denied bool, exact bool) {
	// Plain equality filters still address record data and remain exact.
	if domain.IsSystemTimeField(f.Field) &&
		(f.Op == PolicyNeq || (f.Op == PolicyIn && len(f.Values) > 1)) {
		return nil, nil, false, false
	}
	switch f.Op {
	case "", PolicyAllowAll:
		return nil, nil, false, true
	case PolicyDenyAll:
		return nil, nil, true, true
	case PolicyEq:
		if f.Field == "" {
			return nil, nil, true, true
		}
		if _, ok := res.Field(f.Field); !ok {
			return nil, nil, false, false
		}
		return []domain.Eq{{Field: f.Field, Value: f.Value}}, nil, false, true
	case PolicyNeq:
		if f.Field == "" {
			return nil, nil, true, true
		}
		if _, ok := res.Field(f.Field); !ok {
			return nil, nil, false, false
		}
		return nil, []domain.Filter{domain.FilterOr(domain.FilterIsNull(f.Field), domain.FilterNe(f.Field, f.Value))}, false, true
	case PolicyIn:
		if f.Field == "" || len(f.Values) == 0 {
			return nil, nil, true, true
		}
		if _, ok := res.Field(f.Field); !ok {
			return nil, nil, false, false
		}
		if len(f.Values) == 1 {
			return []domain.Eq{{Field: f.Field, Value: f.Values[0]}}, nil, false, true
		}
		vals := append([]string(nil), f.Values...)
		return nil, []domain.Filter{domain.FilterIn(f.Field, vals...)}, false, true
	case PolicyAnd:
		allExact := true
		for _, c := range f.Children {
			ce, cp, cd, cx := c.ToStorageFiltersForResource(res)
			if cd {
				return nil, nil, true, true
			}
			eqs = append(eqs, ce...)
			preds = append(preds, cp...)
			if !cx {
				allExact = false
			}
		}
		return eqs, preds, false, allExact
	case PolicyOr:
		df, ok, den := f.toDomainFilter(res)
		if den {
			return nil, nil, true, true
		}
		if !ok {
			return nil, nil, false, false
		}
		return nil, []domain.Filter{df}, false, true
	default:
		return nil, nil, true, true
	}
}
