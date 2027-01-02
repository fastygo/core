package manifest

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// jsonSchema validates the JSON Schema keywords used by the bundled screen schemas.
type jsonSchema struct {
	root  any
	mu    sync.Mutex
	regex map[string]*regexp.Regexp
}

type schemaIssue struct {
	path    string
	message string
}

type schemaUse struct {
	kind  string
	value string
	path  string
}

func newJSONSchema(root any) *jsonSchema {
	return &jsonSchema{root: root, regex: map[string]*regexp.Regexp{}}
}

func (s *jsonSchema) match(pattern, v string) bool {
	s.mu.Lock()
	re, ok := s.regex[pattern]
	if !ok {
		var err error
		re, err = regexp.Compile(pattern)
		if err != nil {
			s.mu.Unlock()
			panic(fmt.Sprintf("invalid bundled schema pattern %q: %v", pattern, err))
		}
		s.regex[pattern] = re
	}
	s.mu.Unlock()
	return re.MatchString(v)
}

func (s *jsonSchema) resolve(ref string) any {
	var v = s.root
	for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		m, _ := v.(map[string]any)
		v = m[part]
	}
	if v == nil {
		panic("unresolved bundled schema reference " + ref)
	}
	return v
}

type checkResult struct {
	issues []schemaIssue
	uses   []schemaUse
}

func (s *jsonSchema) validate(v any) checkResult {
	var r checkResult
	s.check(s.root, v, "", &r, 1)
	return r
}

func pointer(p, k string) string {
	return p + "/" + strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
}

func schemaType(t string, v any) bool {
	switch t {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "null":
		return v == nil
	case "number":
		_, ok := v.(float64)
		return ok
	case "integer":
		n, ok := v.(float64)
		return ok && n == math.Trunc(n)
	}
	return false
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// maxSchemaDepth bounds the recursion of check over nested schemas, $ref
// chains (including reference cycles) and nested values. It matches the
// nesting limit of encoding/json (10000).
const maxSchemaDepth = 10000

func (s *jsonSchema) check(schema, v any, p string, r *checkResult, depth int) {
	if depth > maxSchemaDepth {
		r.issues = append(r.issues, schemaIssue{p, fmt.Sprintf("nesting exceeds %d", maxSchemaDepth)})
		return
	}
	fail := func(format string, a ...any) {
		r.issues = append(r.issues, schemaIssue{p, fmt.Sprintf(format, a...)})
	}
	if b, ok := schema.(bool); ok {
		if !b {
			fail("value is not allowed")
		}
		return
	}
	m, _ := schema.(map[string]any)
	if ref, ok := m["$ref"].(string); ok {
		s.check(s.resolve(ref), v, p, r, depth+1)
	}
	if t, ok := m["type"]; ok {
		var types []string
		switch x := t.(type) {
		case string:
			types = []string{x}
		case []any:
			for _, y := range x {
				types = append(types, y.(string))
			}
		}
		valid := false
		for _, x := range types {
			valid = valid || schemaType(x, v)
		}
		if !valid {
			fail("expected %s", strings.Join(types, " or "))
		}
	}
	if c, ok := m["const"]; ok && !reflect.DeepEqual(c, v) {
		fail("expected %s", compact(c))
	}
	if e, ok := m["enum"].([]any); ok {
		valid := false
		for _, x := range e {
			valid = valid || reflect.DeepEqual(x, v)
		}
		if !valid {
			fail("expected one of %s", compact(e))
		}
	}
	if str, ok := v.(string); ok {
		if n, ok := m["minLength"].(float64); ok && len([]rune(str)) < int(n) {
			fail("minimum length is %d", int(n))
		}
		if n, ok := m["maxLength"].(float64); ok && len([]rune(str)) > int(n) {
			fail("maximum length is %d", int(n))
		}
		if pat, ok := m["pattern"].(string); ok && !s.match(pat, str) {
			fail("%q does not match %s", str, pat)
		}
		if icon, ok := m["x-icon"]; ok && icon != false {
			r.uses = append(r.uses, schemaUse{iconKind(icon), str, p})
		}
	}
	if n, ok := v.(float64); ok {
		if x, ok := m["minimum"].(float64); ok && n < x {
			fail("must be >= %v", x)
		}
		if x, ok := m["maximum"].(float64); ok && n > x {
			fail("must be <= %v", x)
		}
		if x, ok := m["exclusiveMinimum"].(float64); ok && n <= x {
			fail("must be > %v", x)
		}
		if x, ok := m["exclusiveMaximum"].(float64); ok && n >= x {
			fail("must be < %v", x)
		}
		if x, ok := m["multipleOf"].(float64); ok && math.Mod(n, x) != 0 {
			fail("must be a multiple of %v", x)
		}
	}
	if a, ok := v.([]any); ok {
		if n, ok := m["minItems"].(float64); ok && len(a) < int(n) {
			fail("minimum items is %d", int(n))
		}
		if n, ok := m["maxItems"].(float64); ok && len(a) > int(n) {
			fail("maximum items is %d", int(n))
		}
		if u, _ := m["uniqueItems"].(bool); u {
		unique:
			for i := range a {
				for j := 0; j < i; j++ {
					if reflect.DeepEqual(a[i], a[j]) {
						fail("items must be unique")
						break unique
					}
				}
			}
		}
		prefix, _ := m["prefixItems"].([]any)
		for i, x := range a {
			ip := pointer(p, fmt.Sprint(i))
			if i < len(prefix) {
				s.check(prefix[i], x, ip, r, depth+1)
			} else if items, ok := m["items"]; ok {
				s.check(items, x, ip, r, depth+1)
			}
		}
	}
	if o, ok := v.(map[string]any); ok {
		if req, ok := m["required"].([]any); ok {
			for _, k := range req {
				if _, exists := o[k.(string)]; !exists {
					fail("missing required property %q", k)
				}
			}
		}
		if n, ok := m["minProperties"].(float64); ok && len(o) < int(n) {
			fail("minimum properties is %d", int(n))
		}
		if n, ok := m["maxProperties"].(float64); ok && len(o) > int(n) {
			fail("maximum properties is %d", int(n))
		}
		if dep, ok := m["dependentRequired"].(map[string]any); ok {
			for k, deps := range dep {
				if _, exists := o[k]; exists {
					for _, d := range deps.([]any) {
						if _, exists := o[d.(string)]; !exists {
							fail("%q requires %q", k, d)
						}
					}
				}
			}
		}
		props, _ := m["properties"].(map[string]any)
		for _, k := range sortedKeys(o) {
			kp := pointer(p, k)
			if names, ok := m["propertyNames"]; ok {
				s.check(names, k, kp, r, depth+1)
			}
			if sub, ok := props[k]; ok {
				s.check(sub, o[k], kp, r, depth+1)
			} else if add, ok := m["additionalProperties"]; ok {
				if b, isBool := add.(bool); isBool && !b {
					r.issues = append(r.issues, schemaIssue{p, fmt.Sprintf("unknown property %q", k)})
				} else {
					s.check(add, o[k], kp, r, depth+1)
				}
			}
		}
	}
	if all, ok := m["allOf"].([]any); ok {
		for _, sub := range all {
			s.check(sub, v, p, r, depth+1)
		}
	}
	for _, kind := range []string{"anyOf", "oneOf"} {
		branches, ok := m[kind].([]any)
		if !ok {
			continue
		}
		var results []checkResult
		valid := -1
		count := 0
		for i, sub := range branches {
			var br checkResult
			s.check(sub, v, p, &br, depth+1)
			results = append(results, br)
			if len(br.issues) == 0 {
				count++
				if valid < 0 {
					valid = i
				}
			}
		}
		if count == 1 || (kind == "anyOf" && count > 1) {
			r.uses = append(r.uses, results[valid].uses...)
			continue
		}
		if count > 1 {
			fail("matches more than one allowed form")
			continue
		}
		// Report the branch that gets deepest, similar to the TypeScript validator.
		best, bestScore := -1, -1<<30
		for i, br := range results {
			depth := 0
			mismatch := false
			for _, is := range br.issues {
				if d := len(is.path) - len(p); d > depth {
					depth = d
				}
				if is.path == p && (strings.HasPrefix(is.message, "expected object") || strings.HasPrefix(is.message, "expected array") ||
					strings.HasPrefix(is.message, "expected string") || strings.HasPrefix(is.message, "missing required property") ||
					strings.HasPrefix(is.message, "expected ")) {
					mismatch = true
				}
			}
			score := depth - len(br.issues)*2
			if mismatch {
				score -= 1000
			}
			if score > bestScore {
				best, bestScore = i, score
			}
		}
		if _, isObj := v.(map[string]any); isObj && best >= 0 && bestScore >= -4 {
			r.issues = append(r.issues, results[best].issues...)
		} else {
			fail("value %s does not match any allowed form", compact(v))
		}
	}
	if not, ok := m["not"]; ok {
		var br checkResult
		s.check(not, v, p, &br, depth+1)
		if len(br.issues) == 0 {
			fail("matches a forbidden form")
		}
	}
	if cond, ok := m["if"]; ok {
		var br checkResult
		s.check(cond, v, p, &br, depth+1)
		branch := "else"
		if len(br.issues) == 0 {
			branch = "then"
		}
		if sub, ok := m[branch]; ok {
			s.check(sub, v, p, r, depth+1)
		}
	}
}

func compact(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func iconKind(icon any) string {
	if v, ok := icon.(string); ok && v == "registry-or-file" {
		return "icon-or-file"
	}
	return "icon"
}
