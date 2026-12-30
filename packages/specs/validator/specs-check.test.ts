import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { cpSync, mkdirSync, readdirSync, mkdtempSync, readFileSync, rmSync, unlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { validateSpecs } from "./specs-check";

const repo = resolve(import.meta.dir, "..", "..", "..");
let root: string;

beforeEach(() => {
  root = mkdtempSync(join(tmpdir(), "adminity-specs-"));
  for (const p of ["packages/specs", "packages/tokens", "packages/icons", "packages/ui/ui/index.svelte.ts"]) {
    mkdirSync(dirname(join(root, p)), { recursive: true });
    cpSync(join(repo, p), join(root, p), { recursive: true });
  }
});
afterEach(() => rmSync(root, { recursive: true, force: true }));

function read(p: string): any { return JSON.parse(readFileSync(join(root, "packages/specs", p), "utf8")); }
function write(p: string, v: any): void {
  const file = join(root, "packages/specs", p);
  mkdirSync(dirname(file), { recursive: true });
  writeFileSync(file, JSON.stringify(v, null, 2));
}
function edit(p: string, fn: (v: any) => void): void { const v = read(p); fn(v); write(p, v); }
function messages(): string[] { return validateSpecs(root).errors.map((e) => e.file + "#" + e.path + ": " + e.message); }
function fails(pattern: RegExp): void {
  const m = messages();
  expect(m.some((x) => pattern.test(x)), m.join("\n")).toBe(true);
}
const button = "design/components/button.json";
const setStyle = (k: string, v: any) => edit(button, (d) => { d.parts.root.base[k] = v; });

describe("valid specs", () => {
  test("the committed skeleton passes", () => {
    expect(messages()).toEqual([]);
  });

  test("every remaining document type passes and composes", () => {
    write("components/search-button.json", {
      specVersion: 1, kind: "component", name: "SearchButton", slots: ["extra"], events: ["search"],
      view: { use: "Button", icon: "search", text: { t: "topbar.search" }, on: { click: "search" },
        children: [{ slot: "extra" }] },
    });
    write("layouts/admin-shell.json", {
      specVersion: 1, kind: "layout", id: "admin-shell", slots: ["content"],
      view: { use: "Box", children: [{ use: "SearchButton" }, { slot: "content" }] },
    });
    write("screens/list.json", {
      specVersion: 1, kind: "screen", id: "list", route: "/r/:dataset/:collection", layout: "admin-shell",
      data: { list: { operation: "listRecords" } },
      actions: { create: { type: "navigate", route: "/new" } },
      view: { use: "Box", children: [
        { use: "Button", variant: "primary", text: { t: "topbar.search" }, icon: { start: "search" },
          on: { click: "create" }, visible: { permission: "create" } },
        { when: { exists: { $: "list.records" } },
          then: { each: { $: "list.records" }, as: "row", key: { $: "row.id" },
            do: { use: "Text", text: { $: "row.id" } } },
          else: { use: "Separator" } },
      ] },
    });
    write("resources/contacts.json", {
      specVersion: 1, kind: "resource", resource: "sales/contacts", icon: "search",
      fields: { name: { control: "input", cell: "text", label: { t: "topbar.search" } } },
      list: { columns: ["name"], pageSize: 24 },
    });
    write("fixtures/list.json", {
      specVersion: 1, kind: "fixture", id: "list-default", target: { kind: "screen", id: "list" },
      locale: "ru", density: "compact", state: "default", data: { list: { records: [{ id: "1" }] } },
    });
    expect(messages()).toEqual([]);
  });

  test("4px and 12px are allowed for inner control padding", () => {
    setStyle("padding", { block: 4, inline: 12 });
    expect(messages()).toEqual([]);
  });

  test("dark mode inherits tokens declared only in the light mode of the same skin", () => {
    // radius.default is declared only in each skin's light block.
    expect(read("design/tokens.json").tokens["radius.default"].value.$skin).toBe("--radius");
    expect(messages()).toEqual([]);
  });
});

describe("invalid specs", () => {
  test("schema rejects CSS and unknown properties", () => {
    edit("screens/topbar.json", (d) => { d.view.style = "padding: 8px"; });
    fails(/unknown property "style"/);
    setStyle("background", "#ff0000");
    fails(/button\.json#\/parts\/root\/base\/background/);
  });

  test("schema rejects unknown states, missing density and literal text", () => {
    edit(button, (d) => { d.parts.root.states.pressed = {}; });
    fails(/unknown property "pressed"/);
    edit(button, (d) => { delete d.parts.root.states.pressed; delete d.parts.root.density.compact; });
    fails(/missing required property "compact"/);
    edit("screens/topbar.json", (d) => { d.view.text = "Literal text"; });
    fails(/screens\/topbar\.json/);
  });

  test("grid rejects off-grid values and 4px outside control padding", () => {
    setStyle("gap", 6);
    fails(/6 violates the grid/);
    edit(button, (d) => { d.control = false; d.parts.root.base.gap = 4; });
    fails(/4 violates the grid/);
    edit(button, (d) => { d.control = true; });
    setStyle("gap", 8);
    edit("design/density.json", (d) => { d.densities.compact.pagePadding = 4; });
    fails(/density\.json#.*4 violates the grid/);
    setStyle("padding", 2);
    fails(/2 violates the grid/);
  });

  test("4px padding is rejected on a non-control component", () => {
    edit(button, (d) => { d.control = false; d.parts.root.base.padding = 4; });
    fails(/4 violates the grid/);
  });

  test("grid follows spacing tokens", () => {
    edit("design/tokens.json", (d) => { d.tokens["space.inner"] = { type: "spacing", value: 4 }; });
    setStyle("padding", { $token: "space.inner" });
    expect(messages()).toEqual([]);
    edit(button, (d) => { d.control = false; d.parts.root.base.gap = { $token: "space.inner" }; });
    fails(/4 violates the grid/);
  });

  test("unknown, mistyped and cyclic tokens fail", () => {
    setStyle("foreground", { $token: "color.missing" });
    fails(/unknown token "color.missing"/);
    setStyle("foreground", { $token: "font.sans" });
    fails(/expected color/);
    edit("design/tokens.json", (d) => {
      d.tokens["color.a"] = { type: "color", value: { $token: "color.b" } };
      d.tokens["color.b"] = { type: "color", value: { $token: "color.a" } };
    });
    fails(/cyclic token reference/);
  });

  test("a token must exist in every skin and mode", () => {
    const file = join(root, "packages/tokens/skins/grafite.css");
    let css = readFileSync(file, "utf8");
    css = css.replace(/--primary\s*:/g, "--removed-primary:");
    writeFileSync(file, css);
    fails(/--primary is missing or unresolved in grafite\/light/);
    fails(/--primary is missing or unresolved in grafite\/dark/);
  });

  test("a broken alias in one dark skin fails", () => {
    const file = join(root, "packages/tokens/skins/minimal.css");
    const css = readFileSync(file, "utf8");
    const i = css.indexOf('[data-skin="minimal"]:is(.dark');
    expect(i).toBeGreaterThan(0);
    writeFileSync(file, css.slice(0, i) + css.slice(i).replace("--ring:", "--ring: var(--absent); --old-ring:"));
    fails(/--ring is missing or unresolved in minimal\/dark/);
  });

  test("translations must have matching keys and placeholders", () => {
    edit("i18n/ru.json", (d) => { delete d["topbar.menu"]; d["extra.key"] = "Ещё"; });
    fails(/ru\.json.*missing translation for "topbar.menu"/);
    fails(/en\.json.*missing translation for "extra.key"/);
    edit("i18n/en.json", (d) => { d["topbar.search"] = "Search {name}"; });
    fails(/placeholders differ/);
    edit("screens/topbar.json", (d) => { d.view.text = { t: "unknown.key" }; });
    fails(/unknown translation key "unknown.key"/);
  });

  test("icons must exist in the icon registry and on disk", () => {
    edit("screens/topbar.json", (d) => { d.view.icon = "missing-icon"; });
    fails(/unknown icon "missing-icon"/);
    edit("icons.json", (d) => { d.icons.bell.source = "solid/not-an-icon.svg"; });
    fails(/not-an-icon\.svg does not exist/);
    edit("icons.json", (d) => { d.icons.bell.source = "../outside.svg"; });
    fails(/icons\.json#\/icons\/bell\/source/);
  });

  test("unknown components, variants, actions and compositions cycles fail", () => {
    edit("screens/topbar.json", (d) => {
      d.view.children.push({ use: "Unknown" });
      d.view.children[0].variant = "missing";
      d.view.children[0].on.click = "missing";
    });
    fails(/unknown component "Unknown"/);
    fails(/unknown variant "missing"/);
    fails(/unknown action "missing"/);
    write("components/loop.json", { specVersion: 1, kind: "component", name: "Loop", view: { use: "Loop" } });
    fails(/cyclic component composition/);
  });

  test("missing required files, unknown files and malformed JSON fail", () => {
    unlinkSync(join(root, "packages/specs/i18n/ru.json"));
    fails(/i18n\/ru\.json.*required file is missing/);
    write("screesn/typo.json", {});
    fails(/unknown spec file/);
    writeFileSync(join(root, "packages/specs/fields.json"), "{");
    fails(/invalid JSON/);
  });
});

describe("extended design properties", () => {
  test("controls allow a 4px gap, directly or through a token", () => {
    setStyle("gap", 4);
    expect(messages()).toEqual([]);
    edit("design/tokens.json", (d) => { d.tokens["space.inner"] = { type: "spacing", value: 4 }; });
    setStyle("gap", { $token: "space.inner" });
    expect(messages()).toEqual([]);
    setStyle("gap", 12);
    fails(/12 violates the grid/);
  });

  test("borders and indicators are exempt from the spacing grid", () => {
    setStyle("borderWidth", 2);
    setStyle("indicator", { thickness: 2, position: "bottom", color: { $token: "color.primary" } });
    expect(messages()).toEqual([]);
    setStyle("indicator", { thickness: 2, position: "middle", color: { $token: "color.primary" } });
    fails(/indicator\/position/);
    setStyle("indicator", { thickness: -1, position: "bottom", color: { $token: "color.primary" } });
    fails(/indicator\/thickness/);
    setStyle("indicator", { thickness: 2, position: "bottom", color: { $token: "radius.default" } });
    fails(/indicator\/color.*expected color/);
  });

  test("touch targets are at least 48px on mobile", () => {
    setStyle("touchTargetHeight", { $token: "density.touchTargetHeight" });
    expect(messages()).toEqual([]);
    edit(button, (d) => { d.parts.root.responsive = { md: { touchTargetHeight: 32 } }; });
    expect(messages()).toEqual([]);
    setStyle("touchTargetHeight", 40);
    fails(/touchTargetHeight 40 is below the mobile minimum of 48/);
    setStyle("touchTargetHeight", 48);
    edit(button, (d) => { d.parts.root.density.compact.touchTargetHeight = 32; });
    fails(/density\/compact\/touchTargetHeight.*below the mobile minimum/);
    edit("design/density.json", (d) => { d.densities.comfortable.touchTargetHeight = 32; });
    fails(/density\.json#\/densities\/comfortable\/touchTargetHeight.*below the mobile minimum/);
  });

  test("components and density settings declare custom sizes on the grid", () => {
    edit(button, (d) => {
      d.parts.root.density.comfortable.trackWidth = 40;
      d.parts.root.density.compact.trackWidth = { $token: "density.controlHeight" };
    });
    edit("design/density.json", (d) => {
      d.densities.comfortable.cardGap = 24;
      d.densities.compact.cardGap = 16;
    });
    expect(messages()).toEqual([]);
    edit(button, (d) => { d.parts.root.density.compact.trackWidth = 6; });
    fails(/density\/compact\/trackWidth.*6 violates the grid/);
    edit(button, (d) => { d.parts.root.density.compact.trackWidth = "10px"; });
    fails(/density\/compact\/trackWidth/);
    edit(button, (d) => { d.parts.root.density.compact.trackWidth = { $token: "color.primary" }; });
    fails(/expected spacing or dimension/);
    edit(button, (d) => { d.parts.root.base.trackWidth = 40; });
    fails(/unknown property "trackWidth"/);
    setStyle("style", 8);
    fails(/unknown property "style"|style/);
  });

  test("interactive components describe structured no-JS behavior", () => {
    edit(button, (d) => {
      d.interactive = true;
      d.noJs = { element: "dialog", serverParam: ["menu", "filters"], fallback: { behavior: "server-render" } };
      d.parts.root.noJs = { element: "link", fallback: { screen: "topbar" } };
    });
    expect(messages()).toEqual([]);
    edit(button, (d) => { d.noJs.fallback = { screen: "missing-screen" }; });
    fails(/unknown fallback screen "missing-screen"/);
    edit(button, (d) => { d.noJs = { element: "canvas", fallback: { behavior: "native" } }; });
    fails(/noJs\/element/);
    edit(button, (d) => { d.noJs = { element: "form" }; });
    expect(messages().some((m) => m.startsWith("packages/specs/design/components/button.json"))).toBe(true);
    edit(button, (d) => { delete d.noJs; });
    expect(messages().some((m) => m.startsWith("packages/specs/design/components/button.json"))).toBe(true);
  });

  test("component icons come from the icon registry or icon files", () => {
    const direct = readdirSync(join(root, "packages/icons/solid"))
      .filter((f) => f.endsWith(".svg")).map((f) => f.slice(0, -4))[0];
    expect(direct).toBeDefined();
    edit("icons.json", (d) => { delete d.icons[direct!]; });
    edit(button, (d) => {
      d.parts.root.icon = { name: "search", position: "start" };
      d.parts.root.base.icon = { name: direct, position: "end" };
    });
    expect(messages()).toEqual([]);
    edit(button, (d) => { d.parts.root.icon = { name: "missing-icon", position: "start" }; });
    fails(/unknown icon "missing-icon"/);
    edit(button, (d) => { d.parts.root.icon = { name: "search", position: "top" }; });
    fails(/icon\/position/);
  });

  test("token categories match the referenced skin variables", () => {
    edit("design/tokens.json", (d) => {
      d.tokens["shadow.default"].value = { $skin: "--shadow-lg" };
    });
    expect(messages()).toEqual([]);
    edit("design/tokens.json", (d) => {
      d.tokens["shadow.default"].value = { $skin: "--radius" };
    });
    fails(/shadow\.default.*token type shadow does not match skin token --radius/);
    edit("design/tokens.json", (d) => {
      d.tokens["shadow.default"].value = { $skin: "--shadow" };
      d.tokens["color.primary"].overrides = { sky: { dark: { $skin: "--radius" } } };
    });
    fails(/color\.primary.*token type color does not match skin token --radius.*sky\/dark/);
    edit("design/tokens.json", (d) => {
      d.tokens["radius.default"].value = { $skin: "--primary" };
      d.tokens["font.sans"].value = { $skin: "--shadow" };
      d.tokens["space.bad"] = { type: "spacing", value: { $skin: "--radius" } };
    });
    fails(/radius\.default.*does not match skin token --primary/);
    fails(/font\.sans.*does not match skin token --shadow/);
    fails(/space\.bad.*does not match skin token --radius/);
  });
});

describe("module-only design components", () => {
  test("module directory uses the design-component schema", () => {
    const cms = read(button);
    cms.name = "CmsButton";
    write("design/modules/cms/cms-button.json", cms);
    edit("screens/topbar.json", (d) => {
      d.view.children.push({ use: "CmsButton", design: "cms-button" });
    });
    expect(messages()).toEqual([]);

    edit("design/modules/cms/cms-button.json", (d) => { d.parts.root.base.margin = 6; d.parts.root.base.touchTargetHeight = 32; });
    fails(/design\/modules\/cms\/cms-button\.json.*6 violates the grid/);
    fails(/design\/modules\/cms\/cms-button\.json.*below the mobile minimum/);
    edit("design/modules/cms/cms-button.json", (d) => { delete d.parts.root; });
    fails(/missing required property "root"/);
  });

  test("duplicate and misplaced module components fail", () => {
    write("design/modules/crm/button.json", read(button));
    fails(/duplicate design component file name "button"/);
    fails(/duplicate design component "Button"/);
    write("design/modules/loose.json", read(button));
    fails(/design\/modules\/loose\.json.*unknown spec file/);
  });
});

describe("overlay, media and interaction extensions", () => {
  const menu = "design/components/dropdown-menu.json";
  const screen = "screens/topbar.json";
  const interaction = () => ({
    keyboard: {
      Enter: "open",
      Escape: { component: "close", focus: "root", preventDefault: true },
      ArrowDown: [{ component: "focus-next", target: "content" }],
    },
    aria: {
      role: "button",
      attributes: {
        "aria-label": { t: "topbar.menu" },
        "aria-expanded": { $: "state.open" },
        "aria-controls": { parts: ["content"] },
        "aria-haspopup": "menu",
      },
      live: { politeness: "polite", atomic: true, relevant: ["additions", "text"] },
    },
    bind: {
      value: { source: "list", field: "records", mode: "read" },
      query: { $: "form.query", mode: "write" },
      actions: { select: { action: "openMenu", params: { id: { $: "item.id" } } } },
    },
  });

  test("floating overlay offset allows 4px while ordinary margins keep the 8px grid", () => {
    edit(menu, (d) => {
      const c = d.parts.content;
      c.base.offset = 4;
      c.base.minWidth = "trigger";
      c.base.truncate = { ellipsis: true, lines: 2 };
      c.density.compact.offset = 4;
      c.responsive = { md: { minWidth: "trigger" } };
      c.media = {
        coarse: { touchTargetHeight: 48, offset: 8 },
        fine: { truncate: { ellipsis: true, lines: 1 } },
      };
    });
    expect(messages()).toEqual([]);
    edit(menu, (d) => { d.parts.content.base.margin = 4; });
    fails(/4 violates the grid/);
  });

  test.each([
    ["offset", -4], ["offset", 2], ["offset", 6], ["minWidth", "anything"],
    ["truncate", { ellipsis: true, lines: 0 }], ["truncate", { lines: 2 }],
    ["truncate", { ellipsis: "yes", lines: 1 }], ["truncate", { ellipsis: true, lines: 1, css: "x" }],
  ] as [string, any][])("rejects invalid %s %j", (key, value) => {
    edit(menu, (d) => { d.parts.content.base[key] = value; });
    expect(messages().length).toBeGreaterThan(0);
  });

  test("media conditions support the same pointer values in views", () => {
    edit(screen, (d) => {
      d.view.visible = { any: [{ media: { pointer: "coarse" } }, { media: { pointer: "fine" } }] };
    });
    expect(messages()).toEqual([]);
    edit(screen, (d) => { d.view.visible = { media: { pointer: "touch" } }; });
    fails(/visible/);
    edit(menu, (d) => { d.parts.content.media = { hover: {} }; });
    fails(/unknown property "hover"/);
    edit(menu, (d) => { d.parts.content.media = { coarse: { touchTargetHeight: 32 } }; });
    fails(/below the mobile minimum/);
  });

  test("keyboard, aria and bind are structured on design components, parts and screen elements", () => {
    edit(menu, (d) => {
      for (const [k, v] of Object.entries(interaction())) {
        d[k] = structuredClone(v);
        d.parts.content[k] = structuredClone(v);
      }
    });
    edit(screen, (d) => {
      const x: any = interaction();
      x.keyboard = { Enter: { action: "openMenu" }, Escape: { component: "close" } };
      d.data = { list: { operation: "listRecords" } };
      Object.assign(d.view, x);
    });
    expect(messages()).toEqual([]);
  });

  test("interaction references are checked", () => {
    edit(menu, (d) => {
      d.parts.content.aria = { role: "button", attributes: { "aria-controls": { parts: ["missing"] } } };
      d.parts.content.keyboard = { Escape: { component: "close", focus: "absent" } };
    });
    fails(/unknown part "missing"/);
    fails(/unknown part "absent"/);
    edit(screen, (d) => {
      d.view.keyboard = { Enter: "unknownKeyAction" };
      d.view.bind = {
        value: { source: "missingData", field: "name", mode: "read" },
        actions: { select: { action: "unknownBindAction" } },
      };
    });
    fails(/unknown action "unknownKeyAction"/);
    fails(/unknown action "unknownBindAction"/);
    fails(/unknown data source "missingData"/);
  });

  test.each([
    ["keyboard", { "": "open" }],
    ["keyboard", { Enter: { component: "eval" } }],
    ["keyboard", { Enter: { preventDefault: true } }],
    ["aria", { role: "unknown-role" }],
    ["aria", { attributes: { "aria-label": "Untranslated text" } }],
    ["aria", { attributes: { onclick: true } }],
    ["aria", { attributes: { "aria-expanded": "maybe" } }],
    ["aria", { live: { politeness: "loud" } }],
    ["bind", { value: { source: "list", field: "", mode: "read" } }],
    ["bind", { value: { $: "record.name", mode: "sideways" } }],
    ["bind", { actions: {} }],
    ["bind", {}],
  ] as [string, any][])("rejects invalid %s %j", (key, value) => {
    edit(menu, (d) => { d[key] = value; });
    expect(messages().length).toBeGreaterThan(0);
  });

  test("noJs supports textarea, checkbox and local redirects", () => {
    for (const element of ["textarea", "checkbox", "form"]) {
      edit(menu, (d) => {
        d.noJs = { element, serverParam: "value", redirect: "/r/sales/contacts?saved=1", fallback: { behavior: "submit" } };
      });
      expect(messages()).toEqual([]);
    }
    edit(menu, (d) => { d.parts.content.noJs = { element: "form", redirect: { $: "record.url" }, fallback: { behavior: "submit" } }; });
    expect(messages()).toEqual([]);
  });

  test.each(["https://example.com", "//example.com", "javascript:alert(1)", "/\\example.com", "relative"])(
    "noJs rejects nonlocal redirect %s", (redirect) => {
      edit(menu, (d) => { d.noJs = { element: "form", redirect, fallback: { behavior: "submit" } }; });
      expect(messages().length).toBeGreaterThan(0);
    });
});
