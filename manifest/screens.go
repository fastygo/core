package manifest

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

//go:embed screens.bundle.json
var bundleJSON []byte

type designInfo struct {
	Name      string   `json:"name"`
	Primitive string   `json:"primitive"`
	Parts     []string `json:"parts"`
	Variants  []string `json:"variants"`
	Sizes     []string `json:"sizes"`
	Role      string   `json:"role"`
	Flags     []string `json:"flags"`
}

type screenBundle struct {
	Screen      any               `json:"screen"`
	I18nSchema  any               `json:"i18nSchema"`
	IconsSchema any               `json:"iconsSchema"`
	EN          map[string]string `json:"en"`
	RU          map[string]string `json:"ru"`
	Icons       []string          `json:"icons"`
	IconFiles   []string          `json:"iconFiles"`
	Primitives  []string          `json:"primitives"`
	Components  map[string]struct {
		Slots []string `json:"slots"`
		Flags []string `json:"flags"`
	} `json:"components"`
	Designs map[string]designInfo `json:"designs"`
	Layouts []string              `json:"layouts"`
}

var loadBundle = sync.OnceValue(func() *screenBundle {
	var b screenBundle
	if err := json.Unmarshal(bundleJSON, &b); err != nil {
		panic(err)
	}
	return &b
})

var placeholderRe = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

func placeholders(s string) string {
	set := map[string]bool{}
	for _, m := range placeholderRe.FindAllStringSubmatch(s, -1) {
		set[m[1]] = true
	}
	var out []string
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

func within(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

func readWithin(base, rel string) ([]byte, error) {
	if filepath.IsAbs(rel) {
		return nil, fmt.Errorf("absolute path")
	}
	p := filepath.Join(base, filepath.FromSlash(rel))
	if !within(base, p) {
		return nil, fmt.Errorf("path leaves its directory")
	}
	rb, err := filepath.EvalSymlinks(base)
	if err != nil {
		return nil, err
	}
	rp, err := filepath.EvalSymlinks(p)
	if err != nil {
		return nil, err
	}
	if !within(rb, rp) {
		return nil, fmt.Errorf("path leaves its directory")
	}
	return os.ReadFile(rp)
}

func manifestExtensions(m map[string]any) []error {
	var errs []error
	name, _ := m["name"].(string)
	check := func(field string, v any) {
		p, ok := v.(string)
		if !ok || !assetRe.MatchString(p) {
			errs = append(errs, fmt.Errorf("%s must be a JSON file under design/modules/<name>/", field))
		} else if !strings.HasPrefix(p, "design/modules/"+name+"/") {
			errs = append(errs, fmt.Errorf("%s: %q is outside design/modules/%s/", field, p, name))
		}
	}
	if v, ok := m["i18n"]; ok {
		o, ok := v.(map[string]any)
		if !ok {
			errs = append(errs, fmt.Errorf("i18n must be an object with en and ru paths"))
		} else {
			for _, k := range sortedKeys(o) {
				if k != "en" && k != "ru" && k != "ar" {
					errs = append(errs, fmt.Errorf("i18n: unknown locale %q", k))
				}
			}
			check("i18n.en", o["en"])
			check("i18n.ru", o["ru"])
			if ar, ok := o["ar"]; ok {
				check("i18n.ar", ar)
			}
		}
	}
	if v, ok := m["icons"]; ok {
		check("icons", v)
	}
	return errs
}

var assetRe = regexp.MustCompile(`^design/modules/[a-z][a-z0-9-]*/(?:[a-zA-Z0-9_-]+/)*[a-zA-Z0-9_-]+\.json$`)

// validateModule checks module dictionaries, icons and screens referenced by a structurally valid manifest.
func validateModule(doc []byte, root string) []error {
	var m struct {
		Name    string            `json:"name"`
		Screens []string          `json:"screens"`
		I18n    map[string]string `json:"i18n"`
		Icons   string            `json:"icons"`
	}
	if err := json.Unmarshal(doc, &m); err != nil {
		return []error{err}
	}
	b := loadBundle()
	var errs []error
	read := func(p string, schema any) any {
		data, err := readWithin(root, p)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %v", p, err))
			return nil
		}
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			errs = append(errs, fmt.Errorf("%s: invalid JSON: %v", p, err))
			return nil
		}
		r := newJSONSchema(schema).validate(v)
		for _, is := range r.issues {
			errs = append(errs, fmt.Errorf("%s#%s: %s", p, is.path, is.message))
		}
		if len(r.issues) > 0 {
			return nil
		}
		return v
	}

	locales := []string{"en", "ru"}
	if m.I18n["ar"] != "" {
		locales = append(locales, "ar")
	}
	dict := map[string]map[string]string{"en": {}, "ru": {}, "ar": {}}
	own := map[string]map[string]string{}
	for _, loc := range locales {
		core := b.EN
		if loc == "ru" {
			core = b.RU
		} else if loc == "ar" {
			core = map[string]string{}
		}
		for k, v := range core {
			dict[loc][k] = v
		}
		if p := m.I18n[loc]; p != "" {
			if v, ok := read(p, b.I18nSchema).(map[string]any); ok {
				own[loc] = map[string]string{}
				for _, k := range sortedKeys(v) {
					if _, exists := core[k]; exists {
						errs = append(errs, fmt.Errorf("%s: translation key %q is already defined by core", p, k))
					}
					own[loc][k] = v[k].(string)
					dict[loc][k] = v[k].(string)
				}
			}
		}
	}
	for _, loc := range locales {
		if loc == "en" || own["en"] == nil || own[loc] == nil {
			continue
		}
		for _, pair := range [][2]string{{"en", loc}, {loc, "en"}} {
			from, to := pair[0], pair[1]
			keys := make([]string, 0, len(own[from]))
			for k := range own[from] {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				other, ok := own[to][k]
				if !ok {
					errs = append(errs, fmt.Errorf("%s: missing translation for %q", m.I18n[to], k))
				} else if from == "en" && placeholders(own[from][k]) != placeholders(other) {
					errs = append(errs, fmt.Errorf("%s: placeholders differ between en and %s for %q", m.I18n[to], to, k))
				}
			}
		}
	}

	icons := map[string]bool{}
	for _, i := range b.Icons {
		icons[i] = true
	}
	moduleDir := filepath.Join(root, "design", "modules", m.Name)
	if m.Icons != "" {
		if v, ok := read(m.Icons, b.IconsSchema).(map[string]any); ok {
			entries := v["icons"].(map[string]any)
			for _, name := range sortedKeys(entries) {
				e := entries[name].(map[string]any)
				if icons[name] {
					errs = append(errs, fmt.Errorf("%s: icon %q is already defined by core", m.Icons, name))
				}
				if file, ok := e["file"].(string); ok {
					if _, err := readWithin(moduleDir, file); err != nil {
						errs = append(errs, fmt.Errorf("%s: icon file %s does not exist", m.Icons, file))
						continue
					}
				}
				if source, ok := e["source"].(string); ok && !contains(b.IconFiles, source) {
					errs = append(errs, fmt.Errorf("%s: icon file %s does not exist", m.Icons, source))
					continue
				}
				icons[name] = true
			}
		}
	}

	screenSchema := newJSONSchema(b.Screen)
	seen := map[string]bool{}
	listed := map[string]bool{}
	for _, p := range m.Screens {
		listed[filepath.Clean(filepath.Join(root, filepath.FromSlash(p)))] = true
		data, err := readWithin(root, p)
		if err != nil {
			errs = append(errs, fmt.Errorf("screen %s cannot be read: %v", p, err))
			continue
		}
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			errs = append(errs, fmt.Errorf("%s: invalid JSON: %v", p, err))
			continue
		}
		res := screenSchema.validate(v)
		for _, is := range res.issues {
			errs = append(errs, fmt.Errorf("%s#%s: %s", p, is.path, is.message))
		}
		if len(res.issues) > 0 {
			continue
		}
		d := v.(map[string]any)
		id, _ := d["id"].(string)
		if seen[id] {
			errs = append(errs, fmt.Errorf("%s#/id: duplicate id %q", p, id))
		}
		seen[id] = true
		add := func(fp, format string, a ...any) {
			errs = append(errs, fmt.Errorf("%s#%s: %s", p, fp, fmt.Sprintf(format, a...)))
		}
		for _, u := range res.uses {
			if (u.kind == "icon" || u.kind == "icon-or-file") && !icons[u.value] {
				if u.kind == "icon-or-file" && (contains(b.IconFiles, "solid/"+u.value+".svg") || contains(b.IconFiles, "regular/"+u.value+".svg")) {
					continue
				}
				add(u.path, "unknown icon %q; declare it in the module icons or packages/specs/icons.json", u.value)
			}
		}
		if l, ok := d["layout"].(string); ok && !contains(b.Layouts, l) {
			add("/layout", "unknown layout %q", l)
		}
		actions, _ := d["actions"].(map[string]any)
		sources, _ := d["data"].(map[string]any)
		lookup := func(name string) (designInfo, bool) {
			for _, f := range sortedDesigns(b) {
				if b.Designs[f].Name == name {
					return b.Designs[f], true
				}
			}
			return designInfo{}, false
		}
		var visitParams func(v any, fp string)
		visitParams = func(v any, fp string) {
			switch x := v.(type) {
			case []any:
				for i, y := range x {
					visitParams(y, pointer(fp, fmt.Sprint(i)))
				}
			case map[string]any:
				if t, ok := x["t"].(string); ok {
					for _, loc := range []string{"en", "ru"} {
						if _, exists := dict[loc][t]; !exists {
							add(fp, "unknown translation key %q (%s)", t, loc)
						}
					}
				}
				for _, k := range sortedKeys(x) {
					visitParams(x[k], pointer(fp, k))
				}
			}
		}
		var visit func(v any, p string)
		visit = func(v any, fp string) {
			switch x := v.(type) {
			case []any:
				for i, y := range x {
					visit(y, pointer(fp, fmt.Sprint(i)))
				}
			case map[string]any:
				if t, ok := x["t"].(string); ok {
					for _, loc := range []string{"en", "ru"} {
						if _, exists := dict[loc][t]; !exists {
							add(fp, "unknown translation key %q (%s)", t, loc)
						}
					}
				}
				if use, ok := x["use"].(string); ok {
					design, hasDesign := lookup(use)
					_, isComponent := b.Components[use]
					if !hasDesign && !isComponent && !contains(b.Primitives, use) {
						add(fp+"/use", "unknown component %q", use)
					}
					if sel, ok := x["design"].(string); ok {
						design, hasDesign = b.Designs[sel]
						if !hasDesign {
							add(fp+"/design", "unknown design component %q", sel)
						}
					}
					if flags, ok := x["flags"].(map[string]any); ok {
						allowed := b.Components[use].Flags
						label := use
						if hasDesign {
							allowed = design.Flags
							label = design.Name
						}
						for _, flag := range sortedKeys(flags) {
							if !contains(allowed, flag) {
								add(fp+pointer("/flags", flag), "unknown flag %q for %s", flag, label)
							}
						}
					}
					checkAction := func(action any, ap string) {
						name, _ := action.(string)
						if _, ok := actions[name]; !ok {
							add(ap, "unknown action %q", name)
						}
					}
					if hasDesign {
						if variant, ok := x["variant"].(string); ok && !contains(design.Variants, variant) {
							add(fp+"/variant", "unknown variant %q for %s", variant, design.Name)
						}
						if size, ok := x["size"].(string); ok && !contains(design.Sizes, size) {
							add(fp+"/size", "unknown size %q for %s", size, design.Name)
						}
					}
					if on, ok := x["on"].(map[string]any); ok {
						for _, ev := range sortedKeys(on) {
							checkAction(on[ev], fp+pointer("/on", ev))
						}
					}
					if slots, ok := x["slots"].(map[string]any); ok && isComponent {
						for _, slot := range sortedKeys(slots) {
							if !contains(b.Components[use].Slots, slot) {
								add(fp+pointer("/slots", slot), "unknown slot %q for %s", slot, use)
							}
						}
					}
					if kb, ok := x["keyboard"].(map[string]any); ok {
						for _, key := range sortedKeys(kb) {
							entries, isList := kb[key].([]any)
							if !isList {
								entries = []any{kb[key]}
							}
							for i, entry := range entries {
								kp := fp + pointer("/keyboard", key)
								if isList {
									kp = pointer(kp, fmt.Sprint(i))
								}
								switch e := entry.(type) {
								case string:
									checkAction(e, kp)
								case map[string]any:
									if a, ok := e["action"]; ok {
										checkAction(a, kp+"/action")
									}
									for _, field := range []string{"target", "focus"} {
										if part, ok := e[field].(string); ok && hasDesign && !contains(design.Parts, part) {
											add(kp+"/"+field, "unknown part %q", part)
										}
									}
								}
							}
						}
					}
					if bind, ok := x["bind"].(map[string]any); ok {
						for _, k := range sortedKeys(bind) {
							o, _ := bind[k].(map[string]any)
							if k == "actions" {
								for _, ev := range sortedKeys(o) {
									a, _ := o[ev].(map[string]any)
									checkAction(a["action"], fp+"/bind/actions"+pointer("", ev)+"/action")
								}
							} else if src, ok := o["source"].(string); ok {
								if _, exists := sources[src]; !exists {
									add(fp+"/bind"+pointer("", k)+"/source", "unknown data source %q", src)
								}
							}
						}
					}
					if focus, ok := x["focus"].(map[string]any); ok {
						role := design.Role
						if aria, ok := x["aria"].(map[string]any); ok {
							if r, ok := aria["role"].(string); ok && r != "" {
								role = r
							}
						}
						component := use
						if _, sel := x["design"].(string); sel && hasDesign {
							component = design.Name
						}
						allowed := role == "dialog" || role == "alertdialog"
						for _, n := range []string{component, design.Primitive} {
							if strings.EqualFold(n, "dialog") || strings.EqualFold(n, "sheet") {
								allowed = true
							}
						}
						if !allowed {
							add(fp+"/focus", "focus is only allowed on a dialog or sheet")
						}
						for _, field := range []string{"initial", "restoreTo"} {
							if target, ok := focus[field].(map[string]any); ok && hasDesign {
								part, _ := target["part"].(string)
								if !contains(design.Parts, part) {
									add(fp+"/focus/"+field+"/part", "unknown part %q", part)
								}
							}
						}
					}
					if _, ok := x["currencyField"]; ok && x["format"] != "money" {
						add(fp+"/currencyField", "currencyField requires format money")
					}
				}
				for _, k := range sortedKeys(x) {
					if params, ok := x[k].(map[string]any); ok && k == "params" {
						visitParams(params, pointer(fp, k))
					} else if optimistic, ok := x[k].(map[string]any); ok && k == "optimistic" {
						for _, okk := range sortedKeys(optimistic) {
							if okk == "value" {
								visitParams(optimistic[okk], pointer(pointer(fp, k), okk))
							} else {
								visit(optimistic[okk], pointer(pointer(fp, k), okk))
							}
						}
					} else {
						visit(x[k], pointer(fp, k))
					}
				}
			}
		}
		visit(d, "")
	}

	if info, err := os.Stat(moduleDir); err == nil && info.IsDir() {
		_ = filepath.WalkDir(moduleDir, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || filepath.Ext(p) != ".json" || listed[filepath.Clean(p)] {
				return nil
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			var v map[string]any
			if json.Unmarshal(data, &v) == nil && v["kind"] == "screen" {
				errs = append(errs, fmt.Errorf("%s: screen is not listed in the module manifest", p))
			}
			return nil
		})
	}
	return errs
}

func sortedDesigns(b *screenBundle) []string {
	keys := make([]string, 0, len(b.Designs))
	for k := range b.Designs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
