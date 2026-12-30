import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { cpSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, symlinkSync, unlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { validateSpecs } from "./specs-check";

const repo = resolve(import.meta.dir, "..", "..", "..");
let root: string, other: string;
beforeEach(() => {
  other = mkdtempSync(join(tmpdir(), "module-specs-"));
  root = mkdtempSync(join(tmpdir(), "core-specs-"));
  for (const p of ["packages/specs", "packages/tokens", "packages/icons", "packages/ui/ui/index.svelte.ts"]) {
    mkdirSync(dirname(join(root, p)), { recursive: true });
    cpSync(join(repo, p), join(root, p), { recursive: true });
  }
  setup("billing");
});
afterEach(() => {
  rmSync(root, { recursive: true, force: true });
  rmSync(other, { recursive: true, force: true });
});

const dir = (name = "billing") => join(other, "design/modules", name);
function put(file: string, v: any, name = "billing") {
  const p = join(dir(name), file);
  mkdirSync(dirname(p), { recursive: true });
  writeFileSync(p, typeof v === "string" ? v : JSON.stringify(v, null, 2));
}
const get = (file: string, name = "billing") => JSON.parse(readFileSync(join(dir(name), file), "utf8"));
function change(file: string, fn: (v: any) => void, name = "billing") { const v = get(file, name); fn(v); put(file, v, name); }
function core(p: string, fn: (v: any) => void) {
  const file = join(root, "packages/specs", p);
  const v = JSON.parse(readFileSync(file, "utf8"));
  fn(v);
  writeFileSync(file, JSON.stringify(v));
}
function setup(name: string) {
  const prefix = "design/modules/" + name + "/";
  put("manifest.json", {
    manifestVersion: 2, name, version: "0.1.0", screens: [prefix + "list.json"],
    i18n: { en: prefix + "i18n/en.json", ru: prefix + "i18n/ru.json" },
    icons: prefix + "icons.json",
  }, name);
  put("i18n/en.json", { [name + ".title"]: "Records", [name + ".count"]: "{count} records" }, name);
  put("i18n/ru.json", { [name + ".title"]: "Записи", [name + ".count"]: "Записей: {count}" }, name);
  put("icons.json", { specVersion: 2, kind: "icons", icons: {
    [name + "-custom"]: { file: "icons/custom.svg" },
    [name + "-alias"]: { source: "solid/bell.svg" },
  } }, name);
  put("icons/custom.svg", '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"/>', name);
  put("list.json", {
    specVersion: 1, kind: "screen", id: name + "-list", title: { t: name + ".title" },
    view: { use: "Box", children: [
      { use: "Button", icon: name + "-custom", label: { t: "topbar.menu" } },
      { use: "Button", icon: name + "-alias", label: { t: name + ".title" } },
    ] },
  }, name);
}
const errors = (...names: string[]) =>
  validateSpecs(root, (names.length ? names : ["billing"]).map(dir)).errors.map((e) => e.file + "#" + e.path + ": " + e.message);
function fails(pattern: RegExp) {
  const e = errors();
  expect(e.some((x) => pattern.test(x)), e.join("\n")).toBe(true);
}

describe("module specifications", () => {
  test("merges core and module translations and icons", () => {
    expect(errors()).toEqual([]);
  });

  test("keeps modules isolated from each other", () => {
    setup("inventory");
    expect(errors("billing", "inventory")).toEqual([]);
    change("list.json", (d) => { d.title = { t: "inventory.title" }; d.view.children[0].icon = "inventory-custom"; });
    fails(/unknown translation key "inventory.title"/);
    fails(/unknown icon "inventory-custom"/);
  });

  test("rejects missing dictionaries and translations", () => {
    change("i18n/ru.json", (d) => { delete d["billing.title"]; d["billing.count"] = "Записей"; });
    fails(/missing translation for "billing.title"/);
    fails(/placeholders differ/);
    unlinkSync(join(dir(), "i18n/en.json"));
    fails(/does not exist/);
  });

  test("rejects collisions with core entries", () => {
    change("i18n/en.json", (d) => { d["topbar.menu"] = "Other"; });
    change("i18n/ru.json", (d) => { d["topbar.menu"] = "Другое"; });
    change("icons.json", (d) => { d.icons.bell = { source: "solid/bell.svg" }; });
    fails(/translation key "topbar.menu" is already defined by core/);
    fails(/icon "bell" is already defined by core/);
  });

  test("rejects missing icons and paths outside the module", () => {
    unlinkSync(join(dir(), "icons/custom.svg"));
    change("icons.json", (d) => { d.icons["billing-alias"].source = "solid/does-not-exist.svg"; });
    fails(/icons\/custom.svg does not exist/);
    fails(/solid\/does-not-exist.svg does not exist/);
    change("manifest.json", (d) => { d.i18n.en = "design/modules/other/i18n/en.json"; });
    fails(/outside design\/modules\/billing/);
  });

  test("rejects symlinks leaving the module", () => {
    const icon = join(dir(), "icons/custom.svg");
    unlinkSync(icon);
    symlinkSync(join(root, "packages/icons/solid/bell.svg"), icon);
    fails(/icons\/custom.svg does not exist/);
  });

  test("validates screens against the screen schema and finds unlisted screens", () => {
    change("list.json", (d) => { d.view.text = "Untranslated"; });
    fails(/list.json#\/view\/text/);
    put("extra.json", { specVersion: 2, kind: "screen", id: "extra", view: { use: "Box" } });
    fails(/screen is not listed in the module manifest/);
  });

  test("supports legacy version 1 manifests", () => {
    change("manifest.json", (d) => { d.manifestVersion = 1; delete d.i18n; delete d.icons; });
    put("list.json", { specVersion: 1, kind: "screen", id: "legacy", view: { use: "Box", text: { t: "topbar.menu" } } });
    unlinkSync(join(dir(), "i18n/en.json"));
    expect(errors()).toEqual([]);
    change("manifest.json", (d) => { d.manifestVersion = 3; });
    fails(/manifestVersion/);
  });
});

function richScreen(): any {
  return {
    specVersion: 2, kind: "screen", id: "billing-list",
    data: { records: { operation: "listRecords", params: {
      "filter.group": "open", filter: { status: ["open", "closed"], limit: 10.5, nested: { enabled: true, empty: null } },
      id: { $: "record.id" }, label: { t: "billing.title" }, payload: { use: "not-a-component" },
    } } },
    actions: {
      save: { type: "api", operation: "saveRecord", params: { filter: { group: "open" } },
        optimistic: { target: { $: "records.items" }, value: [], rollbackOnError: true, errorMessage: { t: "billing.title" } } },
    },
    view: { use: "Box", overflowX: "auto", overflowY: "hidden", scrollSnap: { axis: "x", strictness: "mandatory" },
      keyboard: { "/": "save", "Ctrl+/": "save", "?": "save", ".": "save", "-": "save", "+": "save", "[": "save", "]": "save",
        "\\": "save", "^": "save" },
      children: [
        { use: "Text", text: { $: "record.total" }, format: "money", currencyField: "record.currency", align: "end",
          fontVariantNumeric: "tabular-nums", truncate: { ellipsis: true, lines: 2, tooltip: true }, scrollSnapAlign: "start" },
        { use: "Text", text: { $: "record.created" }, format: "date" },
        { use: "Text", text: { $: "record.updated" }, format: "datetime" },
        { use: "Dialog", overlayLayer: "modal", focus: { trap: true, initial: { part: "body" }, restore: "trigger" } },
        { use: "Sheet", overlayLayer: "drawer", focus: { trap: true, initial: "first", restoreTo: { part: "header" } } },
        { use: "Box", behavior: { rollbackOnError: true, search: { showWhenItemsAbove: 10, placeholder: { t: "topbar.search" } } } },
        { use: "Text", text: { t: "billing.title" }, visuallyHidden: true, aria: { role: "status" } },
        { use: "Button", icon: "drag-handle", label: { t: "topbar.menu" } },
        { each: { $: "records.items" }, as: "event", do: { use: "Box", children: [
          { use: "Button", icon: { $: "event.icon" }, label: { t: "billing.title" } },
          { use: "Separator", hideLast: true },
          { use: "Timeline", flags: { showIcon: true, showDate: { $: "event.date" } } },
        ] } },
      ] },
  };
}

describe("specification version 2", () => {
  beforeEach(() => {
    core("design/components/timeline.json", (d) => {
      d.specVersion = 2;
      d.fontVariantNumeric = "tabular-nums";
      d.flags = {
        showIcon: { default: false, show: ["icon"], hide: ["dot"], parts: { icon: { icon: { name: { $: "event.icon" }, position: "start" } } } },
        showDate: { default: true, show: ["datetime"] },
      };
      d.parts.connector.hideLast = true;
      d.parts.root.states = { dragging: { opacity: "muted" }, "drop-target": { borderWidth: 2 } };
      d.parts.root.base.overflowX = "auto";
      d.parts.root.base.overflowY = "hidden";
      d.parts.root.base.scrollSnap = { axis: "y", strictness: "proximity" };
      d.parts.root.base.scrollSnapAlign = "start";
      d.parts.root.base.visuallyHidden = false;
      d.parts.root.density.compact.fontVariantNumeric = "tabular-nums";
      d.parts.title.format = "date";
      d.parts.title.fontVariantNumeric = "normal";
    });
    const d = richScreen();
    put("list.json", d);
    core("screens/topbar.json", (s) => {
      const current = get("list.json");
      // Core screens can use the same nodes when they refer to core translations.
      current.id = "topbar";
      delete current.data.records.params.label;
      current.actions.save.optimistic.errorMessage = { t: "topbar.menu" };
      current.view.children[6].text = { t: "topbar.menu" };
      current.view.children[8].do.children[0].label = { t: "topbar.menu" };
      Object.assign(s, current);
    });
  });

  test("accepts formatting, interactions, flags and dynamic icons", () => {
    expect(errors()).toEqual([]);
  });

  test("accepts every supported punctuation key in component specs", () => {
    for (const key of Array.from("/?!.,;:'\"-_=+*[]{}()<>|" + "\\^#$%&@~" + String.fromCharCode(96))) {
      core("design/components/dialog.json", (d) => { d.keyboard = { [key]: { component: "close" }, ["Ctrl+" + key]: { component: "close" } }; });
      expect(errors()).toEqual([]);
    }
  });

  test("accepts interaction settings on button control components", () => {
    core("design/components/button.json", (d) => {
      d.specVersion = 2;
      d.fontVariantNumeric = "tabular-nums";
      d.overlayLayer = "tooltip";
      d.behavior = { rollbackOnError: true };
      d.parts.root.states.dragging = { opacity: "muted" };
      d.parts.root.states["drop-target"] = { opacity: "full" };
    });
    expect(errors()).toEqual([]);
  });

  test("rejects invalid new fields", () => {
    const invalid: ((v: any) => void)[] = [
      (v) => { v.children[0].format = "percent"; },
      (v) => { v.children[0].align = "middle"; },
      (v) => { v.children[0].fontVariantNumeric = "wide"; },
      (v) => { v.children[0].numeric = "tabular"; },
      (v) => { v.overflowX = "clip"; },
      (v) => { v.scrollSnap = { axis: "diagonal" }; },
      (v) => { v.children[3].overlayLayer = 100; },
      (v) => { v.children[5].behavior.search.showWhenItemsAbove = -1; },
      (v) => { v.keyboard.UnknownKey = "save"; },
      (v) => { v.children[6].visuallyHidden = "yes"; },
      (v) => { v.children[8].do.children[2].flags.showIcon = "yes"; },
    ];
    for (const fn of invalid) {
      const d = richScreen();
      fn(d.view); put("list.json", d);
      expect(errors().length, JSON.stringify(d.view)).toBeGreaterThan(0);
    }
  });

  test("checks semantic constraints", () => {
    change("list.json", (d) => {
      d.view.children[0].currencyField = "record.currency";
      d.view.children[0].format = "date";
      d.view.focus = { trap: true };
      d.view.children[3].focus.initial = { part: "missing" };
      d.view.children[8].do.children[2].flags.unknown = true;
    });
    core("design/components/timeline.json", (d) => { d.flags.showDate.show = ["missing"]; });
    fails(/currencyField requires format/);
    fails(/focus is only allowed on a dialog or sheet/);
    fails(/unknown part "missing"/);
    fails(/unknown flag "unknown"/);
    fails(/timeline.json#\/flags\/showDate\/show\/0/);
  });

  test("still rejects malformed parameter bindings", () => {
    change("list.json", (d) => { d.data.records.params.bad = { $: 12 }; });
    fails(/list.json#\/data\/records\/params/);
    change("list.json", (d) => { d.data.records.params.bad = { t: "billing.missing" }; });
    fails(/unknown translation key "billing.missing"/);
  });

  test("existing version 1 component specs remain valid", () => {
    rmSync(join(root, "packages/specs/design/components"), { recursive: true });
    cpSync(join(repo, "packages/specs/design/components"), join(root, "packages/specs/design/components"), { recursive: true });
    put("list.json", { specVersion: 1, kind: "screen", id: "legacy", view: { use: "Box" } });
    unlinkSync(join(root, "packages/specs/screens/topbar.json"));
    cpSync(join(repo, "packages/specs/screens/topbar.json"), join(root, "packages/specs/screens/topbar.json"));
    const files = readdirSync(join(root, "packages/specs/design/components")).filter((f) => f.endsWith(".json"));
    expect(files.length).toBeGreaterThanOrEqual(35);
    expect(errors()).toEqual([]);
  });

  test("accepts per-breakpoint columns, reload actions, and text/label keys on design components", () => {
    change("list.json", (d) => {
      d.view.columns = { base: 1, lg: 2 };
      d.actions.retry = { type: "reload", source: "records" };
      d.actions.retryAll = { type: "reload" };
    });
    core("design/components/timeline.json", (d) => {
      d.parts.root.text = { t: "history.empty" };
      d.parts.root.label = { t: "history.retry" };
    });
    expect(errors()).toEqual([]);

    change("list.json", (d) => { d.view.columns = { base: 1, huge: 4 }; });
    fails(/list\.json#\/view\/columns/);

    change("list.json", (d) => { d.view.columns = 2; });
    core("design/components/timeline.json", (d) => {
      d.parts.root.text = { t: "unknown.missingKey" };
    });
    fails(/unknown translation key "unknown\.missingKey"/);
  });
});
