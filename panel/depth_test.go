package panel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/fastygo/core/schema"
)

func nestedArrays(depth int) any {
	var v any = "leaf"
	for i := 0; i < depth; i++ {
		v = []any{v}
	}
	return v
}

func nestedPolicy(depth int) PolicyFilter {
	f := FieldEq("owner", "ann")
	for i := 1; i < depth; i++ {
		f = PolicyFilter{Op: PolicyOr, Children: []PolicyFilter{f, FieldEq("owner", "bob")}}
	}
	return f
}

func TestPolicyFilterDepthLimit(t *testing.T) {
	row := Row{Data: map[string]any{"owner": "ann"}}
	if !nestedPolicy(maxPolicyDepth).Matches(row) {
		t.Fatalf("policy nested %d levels should still match", maxPolicyDepth)
	}
	res := schema.Resource{}
	for _, depth := range []int{maxPolicyDepth + 1, 1000, 200000} {
		deep := nestedPolicy(depth)
		if deep.Matches(row) {
			t.Errorf("policy nested %d levels should be denied", depth)
		}
		if _, _, denied, _ := deep.ToStorageFilters(); !denied {
			t.Errorf("ToStorageFilters: policy nested %d levels should be denied", depth)
		}
		if _, _, denied, _ := deep.ToStorageFiltersForResource(res); !denied {
			t.Errorf("ToStorageFiltersForResource: policy nested %d levels should be denied", depth)
		}
	}
}

func TestStrAndMarkdownDepthLimit(t *testing.T) {
	if got := str(nestedArrays(50)); got != "leaf" {
		t.Fatalf("str of nested arrays = %q", got)
	}
	// Values built in Go can nest deeper than JSON allows; both walks must return.
	_ = str(nestedArrays(500000))
	if cleanMarkdownValue(nestedArrays(500000)) == nil {
		t.Fatal("cleanMarkdownValue dropped a deep value")
	}
}

// nestedSessionObjects returns a session data object nested depth levels deep.
func nestedSessionObjects(depth int) string {
	return strings.Repeat(`{"k":`, depth) + `{"leaf":1}` + strings.Repeat("}", depth)
}

func TestMergeSessionPayloadsDepthLimit(t *testing.T) {
	payload := func(data string) []byte { return []byte(`{"data":` + data + `}`) }
	shallow := nestedSessionObjects(20)
	if _, ok := mergeSessionPayloads(payload(shallow), payload(shallow), payload(shallow)); !ok {
		t.Fatal("shallow nested session objects should merge")
	}

	// Nested deeper than encoding/json accepts: rejected before merging.
	tooDeep := nestedSessionObjects(10001)
	if _, ok := mergeSessionPayloads(payload(tooDeep), payload(nestedSessionObjects(10002)), payload(tooDeep)); ok {
		t.Fatal("session payload nested deeper than 10000 should be rejected")
	}

	// Maps built without decoding: the merge itself stops at maxNestingDepth.
	nest := func(depth int) map[string]json.RawMessage {
		raw := `{"leaf":1}`
		for i := 0; i < depth; i++ {
			raw = `{"k":` + raw + `}`
		}
		return map[string]json.RawMessage{"k": json.RawMessage(raw)}
	}
	if _, ok := mergeSessionMaps(nest(100), nest(101), nest(100)); !ok {
		t.Fatal("session objects nested 100 levels should merge")
	}
	tooDeepFlag := false
	_ = mergeSessionMap(nest(10), nest(11), nest(10), maxNestingDepth+1, &tooDeepFlag)
	if !tooDeepFlag {
		t.Fatal("mergeSessionMap should report nesting beyond maxNestingDepth")
	}
}

func FuzzMergeSessionPayloads(f *testing.F) {
	f.Add([]byte(`{"data":{"a":1}}`), []byte(`{"data":{"a":2}}`), []byte(`{"data":{"b":3}}`))
	f.Add([]byte(`{"data":`+nestedSessionObjects(500)+`}`), []byte(`{"data":`+nestedSessionObjects(500)+`}`), []byte(`{"data":{}}`))
	f.Add([]byte(strings.Repeat("[", 20000)), []byte("{}"), []byte("{}"))
	f.Fuzz(func(t *testing.T, original, current, stored []byte) {
		_, _ = mergeSessionPayloads(original, current, stored)
		_, _ = mergeSessionPayloadsTracked(nil, original, current, stored)
	})
}

func FuzzPolicyFilterMatches(f *testing.F) {
	f.Add(1)
	f.Add(maxPolicyDepth)
	f.Add(maxPolicyDepth + 1)
	f.Add(100000)
	row := Row{Data: map[string]any{"owner": "ann"}}
	f.Fuzz(func(t *testing.T, depth int) {
		if depth < 1 || depth > 300000 {
			t.Skip()
		}
		p := nestedPolicy(depth)
		_ = p.Matches(row)
		_, _, _, _ = p.ToStorageFilters()
	})
}
