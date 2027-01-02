package panel

// maxNestingDepth bounds recursive walks over nested JSON values and session
// objects. It matches the nesting limit of encoding/json and of
// fastygo/server's portable JSON (10000), so any value that decoded from JSON
// is accepted, while values built in Go cannot drive recursion without bound.
// An unbounded recursion ends in a fatal stack overflow, which would stop the
// single process of an installation.
const maxNestingDepth = 10000

// maxPolicyDepth bounds the nesting of PolicyFilter trees. It matches
// fastygo/server's maxFilterDepth (32) for domain filters.
const maxPolicyDepth = 32

// policyDeeperThan reports whether the filter tree nests deeper than limit.
// The walk is iterative, so it is safe on arbitrarily deep trees.
func policyDeeperThan(f PolicyFilter, limit int) bool {
	type node struct {
		f     PolicyFilter
		depth int
	}
	stack := []node{{f, 1}}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n.depth > limit {
			return true
		}
		for _, c := range n.f.Children {
			stack = append(stack, node{c, n.depth + 1})
		}
	}
	return false
}
