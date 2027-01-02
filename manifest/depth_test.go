package manifest

import (
	"encoding/json"
	"strings"
	"testing"
)

func nestedArraysJSON(depth int) string {
	return strings.Repeat("[", depth) + strings.Repeat("]", depth)
}

func hasNestingIssue(r checkResult) bool {
	for _, is := range r.issues {
		if strings.Contains(is.message, "nesting exceeds") {
			return true
		}
	}
	return false
}

func TestSchemaCheckDepthLimit(t *testing.T) {
	// A $ref that points at itself recurses without descending into the value.
	cycle := map[string]any{"$ref": "#/$defs/a", "$defs": map[string]any{"a": map[string]any{"allOf": []any{map[string]any{"$ref": "#/$defs/a"}}}}}
	if r := newJSONSchema(cycle).validate(map[string]any{}); !hasNestingIssue(r) {
		t.Fatalf("$ref cycle should stop at the depth limit, got %v", r.issues)
	}

	// Nested schemas and values within the limit still validate.
	var schema any = map[string]any{"type": "array"}
	var value any = []any{}
	for i := 0; i < 50; i++ {
		schema = map[string]any{"type": "array", "items": schema}
		value = []any{value}
	}
	if r := newJSONSchema(schema).validate(value); len(r.issues) != 0 {
		t.Fatalf("nested value within the limit rejected: %v", r.issues)
	}

	deepSchema := map[string]any{"allOf": []any{}}
	cur := deepSchema
	for i := 0; i < maxSchemaDepth+10; i++ {
		next := map[string]any{}
		cur["allOf"] = []any{next}
		cur = next
	}
	if r := newJSONSchema(deepSchema).validate(nil); !hasNestingIssue(r) {
		t.Fatalf("schema nested deeper than %d should report the depth limit", maxSchemaDepth)
	}
}

func FuzzValidateManifest(f *testing.F) {
	f.Add([]byte(`{"manifestVersion":1,"name":"billing","version":"0.1.0"}`))
	f.Add([]byte(nestedArraysJSON(9999)))
	f.Add([]byte(nestedArraysJSON(20000)))
	f.Add([]byte(`{"manifestVersion":1,"name":"billing","version":"0.1.0","screens":` + nestedArraysJSON(5000) + "}"))
	f.Fuzz(func(t *testing.T, doc []byte) {
		_ = Validate(doc)
	})
}

func FuzzScreenSchema(f *testing.F) {
	f.Add([]byte(`{"id":"list"}`))
	f.Add([]byte(nestedArraysJSON(9999)))
	f.Add([]byte(nestedArraysJSON(20000)))
	f.Add([]byte(`{"sections":` + nestedArraysJSON(3000) + "}"))
	b := loadBundle()
	f.Fuzz(func(t *testing.T, doc []byte) {
		var v any
		if err := json.Unmarshal(doc, &v); err != nil {
			return
		}
		_ = newJSONSchema(b.Screen).validate(v)
	})
}
