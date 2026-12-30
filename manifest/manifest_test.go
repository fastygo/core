package manifest

import (
	"bytes"
	"os"
	"testing"
)

func TestSchemaCopyMatchesSpecs(t *testing.T) {
	b, err := os.ReadFile("../packages/specs/schema/module-manifest.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, Schema) {
		t.Fatal("manifest/module-manifest.schema.json differs from packages/specs/schema")
	}
}

func TestValidate(t *testing.T) {
	good := `{"manifestVersion":1,"name":"billing","version":"0.1.0","entities":[{"dataset":"billing","model":{"version":3,"name":"billing","collections":[]}}],"screens":["design/modules/billing/list.json"],"mcpTools":[{"name":"billing.invoice.send","action":"invoice.send"}]}`
	if errs := Validate([]byte(good)); len(errs) != 0 {
		t.Fatalf("valid manifest rejected: %v", errs)
	}
	for name, doc := range map[string]string{
		"version": `{"manifestVersion":3,"name":"billing","version":"0.1.0"}`,
		"unknown": `{"manifestVersion":1,"name":"billing","version":"0.1.0","extra":1}`,
		"screen":  `{"manifestVersion":1,"name":"billing","version":"0.1.0","screens":["design/modules/other/list.json"]}`,
		"entity":  `{"manifestVersion":1,"name":"billing","version":"0.1.0","entities":[{"dataset":"b","schema":"a.json","model":{"version":3}}]}`,
		"semver":  `{"manifestVersion":1,"name":"billing","version":"one"}`,
	} {
		if errs := Validate([]byte(doc)); len(errs) == 0 {
			t.Errorf("%s: invalid manifest accepted", name)
		}
	}
}
