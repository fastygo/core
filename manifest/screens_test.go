package manifest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateFileModuleScreens(t *testing.T) {
	type fixture map[string]any
	setup := func(t *testing.T) (string, func(string, any)) {
		root := t.TempDir()
		put := func(name string, v any) {
			p := filepath.Join(root, "design", "modules", "billing", filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
				t.Fatal(err)
			}
			var b []byte
			if s, ok := v.(string); ok {
				b = []byte(s)
			} else {
				var err error
				b, err = json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(p, b, 0644); err != nil {
				t.Fatal(err)
			}
		}
		prefix := "design/modules/billing/"
		put("manifest.json", fixture{"manifestVersion": 2, "name": "billing", "version": "0.1.0",
			"screens": []string{prefix + "list.json"},
			"i18n":    fixture{"en": prefix + "i18n/en.json", "ru": prefix + "i18n/ru.json"},
			"icons":   prefix + "icons.json"})
		put("i18n/en.json", fixture{"billing.title": "Records {count}"})
		put("i18n/ru.json", fixture{"billing.title": "Записи {count}"})
		put("icons/custom.svg", "<svg/>")
		put("icons.json", fixture{"specVersion": 2, "kind": "icons", "icons": fixture{
			"billing-custom": fixture{"file": "icons/custom.svg"},
			"billing-alias":  fixture{"source": "solid/bell.svg"}}})
		return root, put
	}
	screen := func() fixture {
		return fixture{"specVersion": 2, "kind": "screen", "id": "billing-list", "title": fixture{"t": "billing.title"},
			"data": fixture{"records": fixture{"operation": "listRecords", "params": fixture{
				"filter.group": "open", "filter": fixture{"status": []any{"open"}, "use": "arbitrary"}}}},
			"actions": fixture{"search": fixture{"type": "event", "event": "search"}},
			"view": fixture{"use": "Box", "keyboard": fixture{"/": "search", "Ctrl+?": "search"},
				"overflowX": "auto", "scrollSnap": fixture{"axis": "x"},
				"children": []any{
					fixture{"use": "Text", "text": fixture{"$": "record.total"}, "format": "money", "align": "end", "fontVariantNumeric": "tabular-nums"},
					fixture{"use": "Button", "icon": "billing-custom", "label": fixture{"t": "topbar.menu"}},
					fixture{"use": "Button", "icon": fixture{"$": "record.icon"}, "label": fixture{"t": "topbar.menu"}},
					fixture{"use": "Dialog", "focus": fixture{"trap": true, "restore": "trigger"}, "overlayLayer": "modal"},
				}}}
	}
	run := func(root string) []error {
		return ValidateFile(filepath.Join(root, "design", "modules", "billing", "manifest.json"), root)
	}
	t.Run("valid", func(t *testing.T) {
		root, put := setup(t)
		put("list.json", screen())
		if errs := run(root); len(errs) != 0 {
			t.Fatal(errs)
		}
	})
	view := func(s fixture) fixture { return s["view"].(fixture) }
	first := func(s fixture) fixture { return view(s)["children"].([]any)[0].(fixture) }
	cases := []struct {
		name, file string
		value      any
		change     func(fixture)
		want       string
	}{
		{name: "schema", change: func(s fixture) { view(s)["text"] = "literal" }, want: "/view/text"},
		{name: "format", change: func(s fixture) { first(s)["format"] = "bad" }, want: "format"},
		{name: "translation", change: func(s fixture) { s["title"] = fixture{"t": "missing.title"} }, want: "unknown translation key"},
		{name: "icon", change: func(s fixture) { view(s)["icon"] = "missing-icon" }, want: "unknown icon"},
		{name: "component", change: func(s fixture) { view(s)["use"] = "UnknownComponent" }, want: "unknown component"},
		{name: "action", change: func(s fixture) { view(s)["on"] = fixture{"click": "missing"} }, want: "unknown action"},
		{name: "focus", change: func(s fixture) { view(s)["focus"] = fixture{"trap": true} }, want: "focus is only allowed"},
		{name: "flag", change: func(s fixture) { view(s)["flags"] = fixture{"extra": true} }, want: "unknown flag"},
		{name: "currency", change: func(s fixture) { view(s)["currencyField"] = "currency" }, want: "currencyField requires"},
		{name: "missing locale", file: "i18n/ru.json", value: fixture{}, want: "missing translation"},
		{name: "placeholder", file: "i18n/ru.json", value: fixture{"billing.title": "Записи"}, want: "placeholders differ"},
		{name: "core collision", file: "i18n/en.json", value: fixture{"billing.title": "Records {count}", "topbar.menu": "Menu"}, want: "already defined by core"},
		{name: "missing icon", file: "icons.json", value: fixture{"specVersion": 2, "kind": "icons", "icons": fixture{"billing-custom": fixture{"file": "icons/missing.svg"}}}, want: "does not exist"},
		{name: "missing alias", file: "icons.json", value: fixture{"specVersion": 2, "kind": "icons", "icons": fixture{"billing-custom": fixture{"source": "solid/missing.svg"}}}, want: "does not exist"},
		{name: "outside module", file: "manifest.json", value: fixture{"manifestVersion": 2, "name": "billing", "version": "0.1.0", "icons": "design/modules/other/icons.json"}, want: "outside design/modules/billing"},
		{name: "unlisted", file: "extra.json", value: fixture{"specVersion": 1, "kind": "screen", "id": "extra", "view": fixture{"use": "Box"}}, want: "not listed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root, put := setup(t)
			s := screen()
			if c.change != nil {
				c.change(s)
			}
			put("list.json", s)
			if c.file != "" {
				put(c.file, c.value)
			}
			errs := run(root)
			for _, e := range errs {
				if strings.Contains(e.Error(), c.want) {
					return
				}
			}
			t.Fatalf("expected error containing %q, got %v", c.want, errs)
		})
	}

	t.Run("symlink", func(t *testing.T) {
		root, put := setup(t)
		put("list.json", screen())
		p := filepath.Join(root, "design", "modules", "billing", "icons", "custom.svg")
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(root, "outside.svg")
		if err := os.WriteFile(outside, []byte("<svg/>"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, p); err != nil {
			t.Fatal(err)
		}
		if errs := run(root); len(errs) == 0 {
			t.Fatal("symlink outside the module was accepted")
		}
	})
}
