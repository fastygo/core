// Package manifest validates module manifests against the versioned module manifest
// JSON Schema in packages/specs/schema/module-manifest.schema.json.
package manifest

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"
)

// Schema is the module manifest JSON Schema. Version 2 is current; version 1 remains valid.
//
//go:embed module-manifest.schema.json
var Schema []byte

// CurrentVersion is the current manifest version. The validator also accepts version 1.
const CurrentVersion = 2

var (
	nameRe    = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	versionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	screenRe  = regexp.MustCompile(`^design/modules/[a-z][a-z0-9-]*/[^/]+\.json$`)
	toolRe    = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][a-z0-9]*)+$`)
)

// Validate checks a manifest document and returns every problem found.
func Validate(doc []byte) []error {
	var m map[string]any
	if err := json.Unmarshal(doc, &m); err != nil {
		return []error{fmt.Errorf("manifest is not a JSON object: %v", err)}
	}
	var errs []error
	fail := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	allowed := map[string]bool{"$schema": true, "manifestVersion": true, "name": true, "version": true, "entities": true,
		"workflows": true, "screens": true, "lazyScreens": true, "i18n": true, "icons": true, "fieldPolicies": true, "fieldPresentations": true, "mcpTools": true}
	for k := range m {
		if !allowed[k] {
			fail("unknown property %q", k)
		}
	}
	if v, ok := m["manifestVersion"].(float64); !ok || (v != 1 && v != CurrentVersion) {
		fail("manifestVersion must be 1 or %d", CurrentVersion)
	}
	name, _ := m["name"].(string)
	if !nameRe.MatchString(name) {
		fail("name must match %s", nameRe)
	}
	if v, _ := m["version"].(string); !versionRe.MatchString(v) {
		fail("version must be a semantic version")
	}
	list := func(key string) []any {
		v, ok := m[key]
		if !ok {
			return nil
		}
		a, ok := v.([]any)
		if !ok {
			fail("%s must be an array", key)
		}
		return a
	}
	obj := func(key string, i int, v any, allowed ...string) map[string]any {
		o, ok := v.(map[string]any)
		if !ok {
			fail("%s[%d] must be an object", key, i)
			return nil
		}
		for k := range o {
			if !contains(allowed, k) {
				fail("%s[%d]: unknown property %q", key, i, k)
			}
		}
		return o
	}
	str := func(o map[string]any, k string) string { s, _ := o[k].(string); return s }

	for i, v := range list("entities") {
		o := obj("entities", i, v, "dataset", "schema", "model")
		if o == nil {
			continue
		}
		if str(o, "dataset") == "" {
			fail("entities[%d]: dataset is required", i)
		}
		_, hasSchema := o["schema"]
		_, hasModel := o["model"]
		if hasSchema == hasModel {
			fail("entities[%d]: exactly one of schema or model is required", i)
		}
		if hasSchema && str(o, "schema") == "" {
			fail("entities[%d]: schema must be a path", i)
		}
		if hasModel {
			model, ok := o["model"].(map[string]any)
			if !ok || model["version"] != float64(3) {
				fail("entities[%d]: model must be an Entity v3 object (version 3)", i)
			}
		}
	}
	for i, v := range list("workflows") {
		o := obj("workflows", i, v, "name", "action", "collection", "states", "transitions")
		if o == nil {
			continue
		}
		if str(o, "name") == "" || str(o, "action") == "" {
			fail("workflows[%d]: name and action are required", i)
		}
	}
	for i, v := range list("screens") {
		s, _ := v.(string)
		if !screenRe.MatchString(s) {
			fail("screens[%d]: %q must be design/modules/<name>/<file>.json", i, s)
		} else if name != "" && !strings.HasPrefix(s, "design/modules/"+name+"/") {
			fail("screens[%d]: %q is outside design/modules/%s/", i, s, name)
		}
	}
	seenLazy := map[string]bool{}
	for i, v := range list("lazyScreens") {
		s, ok := v.(string)
		found := false
		screens, _ := m["screens"].([]any)
		for _, candidate := range screens {
			if ok && candidate == s {
				found = true
			}
		}
		if !ok || !found {
			fail("lazyScreens[%d]: must be a screen path listed in screens", i)
		} else if seenLazy[s] {
			fail("lazyScreens[%d]: duplicate screen %q", i, s)
		}
		seenLazy[s] = true
	}
	for i, v := range list("fieldPolicies") {
		o := obj("fieldPolicies", i, v, "dataset", "collection", "fields")
		if o == nil {
			continue
		}
		if _, ok := o["collection"]; !ok {
			fail("fieldPolicies[%d]: collection is required", i)
		}
		if f, ok := o["fields"]; ok {
			if _, ok := f.([]any); !ok {
				fail("fieldPolicies[%d]: fields must be an array", i)
			}
		}
	}
	for i, v := range list("fieldPresentations") {
		o := obj("fieldPresentations", i, v, "dataset", "collection", "filterOrder", "fields")
		if o == nil {
			continue
		}
		fields, _ := o["fields"].(map[string]any)
		for fname, hv := range fields {
			h, ok := hv.(map[string]any)
			if !ok {
				fail("fieldPresentations[%d].fields.%s must be an object", i, fname)
				continue
			}
			for k, val := range h {
				switch k {
				case "display":
					if val != "badge" && val != "media" {
						fail("fieldPresentations[%d].fields.%s.display must be badge or media", i, fname)
					}
				case "format":
					if val != "date" && val != "datetime" && val != "money" {
						fail("fieldPresentations[%d].fields.%s.format must be date, datetime or money", i, fname)
					}
				case "filterable", "filterChoices":
				default:
					fail("fieldPresentations[%d].fields.%s: unknown property %q", i, fname, k)
				}
			}
		}
	}
	for i, v := range list("mcpTools") {
		o := obj("mcpTools", i, v, "name", "action", "description")
		if o == nil {
			continue
		}
		if !toolRe.MatchString(str(o, "name")) || str(o, "action") == "" {
			fail("mcpTools[%d]: name must be dotted and action is required", i)
		}
	}
	errs = append(errs, manifestExtensions(m)...)
	return errs
}

// ValidateFile validates a manifest file, its module translations and icons, and all referenced screens.
// relative to the repository root (the parent of the design directory).
func ValidateFile(file, root string) []error {
	doc, err := os.ReadFile(file)
	if err != nil {
		return []error{err}
	}
	errs := Validate(doc)
	var m struct {
		Screens  []string `json:"screens"`
		Entities []struct {
			Schema string         `json:"schema"`
			Model  map[string]any `json:"model"`
		} `json:"entities"`
	}
	if json.Unmarshal(doc, &m) != nil {
		return errs
	}
	if len(errs) == 0 {
		errs = append(errs, validateModule(doc, root)...)
	} else {
		for _, s := range m.Screens {
			if _, err := os.Stat(path.Join(root, s)); err != nil {
				errs = append(errs, fmt.Errorf("screen %s does not exist", s))
			}
		}
	}
	for _, e := range m.Entities {
		if e.Schema == "" {
			continue
		}
		b, err := os.ReadFile(path.Join(root, e.Schema))
		if err != nil {
			errs = append(errs, fmt.Errorf("entity schema %s does not exist", e.Schema))
			continue
		}
		var model map[string]any
		if json.Unmarshal(b, &model) != nil || model["version"] != float64(3) {
			errs = append(errs, fmt.Errorf("entity schema %s is not Entity v3", e.Schema))
		}
	}
	return errs
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
