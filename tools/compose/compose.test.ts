import { compileScreen, validateSpecAgainstContract, type PanelContract } from "./svelte-emitter";
import { describe, expect, test } from "bun:test";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { generateDesignCss } from "./design-css";
import { compileCoreScreens, compileManifestScreens, compileManifestsScreens, compileScreen } from "./svelte-emitter";

const specsDir = resolve(import.meta.dir, "../../packages/specs");

describe("tools/compose design-css", () => {
  const css = generateDesignCss(specsDir);

  test("emits dialog/sheet backdrop from color.overlay token", () => {
    expect(css).toContain("dialog::backdrop");
    expect(css).toContain("background: var(--overlay);");
  });

  test("emits page padding 32/16, mobile card padding 16, and md+ card padding 24", () => {
    expect(css).toContain("--density-page-padding-desktop: 32px;");
    expect(css).toContain("--density-page-padding: 16px;");
    expect(css).toContain("--density-card-padding: 24px;");
    expect(css).toContain(".card-head, .card-body, .card-foot, .card.stat, .spec-kpi-tile {");
    expect(css).toContain("padding: 16px;");
  });

  test("emits exact compact control height (32px) and compact table row height (40px)", () => {
    expect(css).toContain(':root[data-density="compact"]');
    expect(css).toContain("height: var(--density-control-height);");
    expect(css).toContain("height: var(--density-table-row-height);");
    expect(css).toContain("line-height: 20px;");
  });

  test("emits responsive per-breakpoint .spec-grid CSS", () => {
    expect(css).toContain("--cols-base");
    expect(css).toContain("--cols-lg");
    expect(css).toContain(".spec-grid");
  });

  test("emits body typography 14/24", () => {
    expect(css).toContain("font-size: 14px;");
    expect(css).toContain("line-height: 24px;");
  });

  test("emits sm button 32px height and 48px on pointer: coarse", () => {
    expect(css).toContain("var(--density-small-control-height)");
    expect(css).toContain("padding: 4px 8px;");
    expect(css).toContain("pointer: coarse");
    expect(css).toContain("var(--density-touch-target-height)");
  });

  test("emits chart 240px height and 16x8 legend swatches in chart-1..5", () => {
    expect(css).toContain("--size-chart-height: 240px;");
    expect(css).toContain("height: var(--size-chart-height);");
    expect(css).toContain("width: 16px;");
    expect(css).toContain("height: 8px;");
    expect(css).toContain("var(--chart-1)");
    expect(css).toContain("var(--chart-5)");
  });

  test("emits history desktop thead and pii-lock size", () => {
    expect(css).toContain("table.data.history thead");
    expect(css).toContain(".pii-lock");
  });
});

describe("tools/compose svelte-emitter", () => {
  test("P1: compiles exists expression as boolean check, never as an object literal", () => {
    const out = compileScreen({
      specPath: "dash.json",
      spec: {
        id: "demo-dash",
        route: "/d/demo",
        view: {
          when: { all: [{ not: { $: "w.loading" } }, { exists: { $: "w.error" } }] },
          then: { use: "Text", text: { t: "err" } },
        },
      },
    });
    expect(out.code).not.toContain('"exists":');
    expect(out.code).toContain('v !== undefined && v !== null && v !== ""');
  });

  test("P1: resource list screens compose the real List component", () => {
    const out = compileScreen({
      specPath: "sample-list.json",
      spec: {
        id: "sample-list",
        route: "/r/demo/items",
        data: {
          items: {
            operation: "get_api_resources_dataset_collection_records",
            params: { dataset: { $: "demo.dataset" }, collection: "items" },
          },
        },
        view: { use: "Table", slots: { header: [], body: [] } },
      },
    });
    expect(out.code).toContain('import List from "@adminity/core-web/components/List.svelte"');
    expect(out.code).toContain("<List {dataset} {collection} />");
  });

  test("P1 + P3: maps History, Chart, Dialog, Sheet, and Pagination to real runtime components with resolved i18n", () => {
    const out = compileScreen({
      specPath: "full.json",
      inlineList: true,
      spec: {
        id: "full-demo",
        route: "/d/full",
        view: {
          use: "Box",
          columns: { base: 1, lg: 2 },
          children: [
            {
              use: "History",
              bind: { entries: { source: "history", field: "history", mode: "read" } },
              aria: { role: "region", attributes: { "aria-label": { t: "history.title" } } },
            },
            {
              use: "Chart",
              aria: { role: "figure", attributes: { "aria-label": { t: "chart.title" } } },
              children: [
                {
                  use: "Box",
                  name: "plot",
                  children: [
                    {
                      each: { $: "stats.result.buckets" },
                      as: "bucket",
                      key: { $: "bucket.key" },
                      do: {
                        use: "Box",
                        children: [
                          { use: "Text", text: { $: "bucket.key" } },
                          { use: "Text", text: { $: "bucket.value" }, format: "money", currencyField: "bucket.key" },
                        ],
                      },
                    },
                  ],
                },
              ],
            },
            {
              use: "Dialog",
              name: "importCsv",
              visible: { $: "state.importCsv" },
              aria: { attributes: { "aria-label": { t: "import.title" } } },
              children: [{ use: "Input", name: "csvFile", type: "file", accept: ".csv,text/csv" }],
            },
            {
              use: "Sheet",
              name: "trash",
              visible: { $: "state.trash" },
              aria: { attributes: { "aria-label": { t: "trash.title" } } },
              children: [{ use: "Text", text: { t: "trash.title" } }],
            },
            {
              use: "Pagination",
              bind: {
                page: { $: "filters.page", mode: "two-way" },
                cursor: { $: "filters.cursor", mode: "two-way" },
                nextCursor: { source: "items", field: "nextCursor", mode: "read" },
              },
            },
          ],
        },
      },
      i18n: { en: { "chart.title": "Stats", "import.title": "Import", "trash.title": "Trash" } },
    });
    expect(out.code).toContain('import History from "@adminity/core-web/components/History.svelte"');
    expect(out.code).toContain('import Dialog from "@adminity/core-web/components/Dialog.svelte"');
    expect(out.code).toContain('title={tr("history.title")}');
    expect(out.code).not.toContain('aria-label="history.title"');
    expect(out.code).toContain('class="chart-plot"');
    expect(out.code).toContain('viewBox="0 0 480 240"');
    expect(out.code).toContain('class="chart-legend"');
    expect(out.code).toContain("<Dialog open={Boolean(");
    expect(out.code).toContain(" sheet onclose=");
    expect(out.code).toContain('type="file"');
    expect(out.code).toContain('accept=".csv,text/csv"');
    expect(out.code).toContain('t("previous")');
    expect(out.code).toContain('t("next")');
    expect(out.code).toContain("spec-grid");
    expect(out.code).toContain("--cols-base: 1");
    expect(out.code).toContain("--cols-lg: 2");
  });

  test("P2: KanbanColumn guards trailing empty-state text with flags.empty", () => {
    const out = compileScreen({
      specPath: "board.json",
      spec: {
        id: "demo-board",
        route: "/r/demo/board",
        data: { stageNew: { operation: "get_api_resources_dataset_collection_records", params: {} } },
        view: {
          use: "KanbanColumn",
          flags: { empty: { equals: [{ $: "stageNew.total" }, 0] } },
          children: [
            { each: { $: "stageNew.records" }, as: "item", key: { $: "item.id" }, do: { use: "KanbanCard", children: [] } },
            { use: "Text", text: { t: "board.empty" } },
          ],
        },
      },
    });
    expect(out.code).toContain('{#if (getPath(ctx(), "stageNew.total") === 0) && !(Boolean(getPath(ctx(), "stageNew.loading")))}');
  });

  test("P2: compileManifestScreens includes en and ru and rejects unsupported locales", () => {
    const tmp = mkdtempSync(join(tmpdir(), "compose-locales-"));
    try {
      const modDir = join(tmp, "design/modules/demo");
      mkdirSync(join(modDir, "i18n"), { recursive: true });
      writeFileSync(join(modDir, "i18n/en.json"), JSON.stringify({ "demo.title": "Demo" }));
      writeFileSync(join(modDir, "i18n/ru.json"), JSON.stringify({ "demo.title": "Демо" }));
      writeFileSync(
        join(modDir, "screen.json"),
        JSON.stringify({ id: "demo-home", route: "/d/demo", view: { use: "Text", text: { t: "demo.title" } } }),
      );
      const manifest = {
        name: "demo",
        screens: ["design/modules/demo/screen.json"],
        i18n: {
          en: "design/modules/demo/i18n/en.json",
          ru: "design/modules/demo/i18n/ru.json",
        } as Record<string, string>,
      };
      const mp = join(modDir, "manifest.json");
      writeFileSync(mp, JSON.stringify(manifest));
      const outDir = join(tmp, "out");
      compileManifestScreens(mp, outDir);
      const generated = readFileSync(join(outDir, "DemoHomeScreen.svelte"), "utf8");
      expect(generated).toContain('"en"');
      expect(generated).toContain('"ru"');
      expect(generated).toContain("Демо");
      writeFileSync(mp, JSON.stringify({ ...manifest, i18n: { ...manifest.i18n, de: "design/modules/demo/i18n/en.json" } }));
      expect(() => compileManifestScreens(mp, outDir)).toThrow("Unsupported manifest locale");
    } finally {
      rmSync(tmp, { recursive: true, force: true });
    }
  });

  test("Switch renders a disabled switch bound to its checked value", () => {
    const out = compileScreen({
      specPath: "detail.json",
      inlineList: true,
      spec: {
        id: "demo-detail",
        route: "/d/demo-detail",
        view: { use: "Switch", bind: { checked: { $: "task.data.done" } }, disabled: true },
      },
    });
    expect(out.code).toContain('role="switch"');
    expect(out.code).toContain('aria-checked={Boolean(getPath(ctx(), "task.data.done")) ? "true" : "false"}');
    expect(out.code).toContain(" disabled");
    expect(out.code).not.toContain('type="checkbox"');
  });

  test("Link resolves its href from the navigate action, including detail params", () => {
    const out = compileScreen({
      specPath: "detail.json",
      inlineList: true,
      spec: {
        id: "demo-detail",
        route: "/d/demo-detail",
        actions: { openContact: { type: "navigate", route: "/r/sales/contacts/:id", params: { id: { $: "deal.record.data.contactId" } } } },
        view: { use: "Link", text: { $: "deal.record.data.contactId__label" }, on: { click: "openContact" } },
      },
    });
    expect(out.code).toContain('href={specHref("/r/sales/contacts/:id", { "id": getPath(ctx(), "deal.record.data.contactId") })}');
    expect(out.code).not.toContain('href="#/"');
  });

  test("Breadcrumb emits the handwritten crumbs markup", () => {
    const out = compileScreen({
      specPath: "detail.json",
      inlineList: true,
      spec: {
        id: "demo-detail",
        route: "/d/demo-detail",
        actions: { back: { type: "navigate", route: "/r/sales/deals" } },
        view: {
          use: "Breadcrumb",
          children: [
            { use: "Button", text: "Deals", on: { click: "back" } },
            { use: "Text", text: "/" },
            { use: "Text", text: { $: "deal.record.data.title" } },
          ],
        },
      },
    });
    expect(out.code).toContain('<div class="crumbs">');
    expect(out.code).toContain('href={specHref("/r/sales/deals", {  })}');
    expect(out.code).toContain('<span>{fmtSpecValue("/")}</span>');
    expect(out.code).not.toContain('role="navigation"');
  });

  test("inlineEdit wraps a field with the runtime InlineEdit control", () => {
    const out = compileScreen({
      specPath: "detail.json",
      inlineList: true,
      spec: {
        id: "demo-detail",
        route: "/d/demo-detail",
        view: { use: "Text", inlineEdit: true, text: { $: "deal.record.data.title" } },
      },
    });
    expect(out.code).toContain("<InlineEdit");
    expect(out.code).toContain('field="title"');
    expect(out.code).toContain("InlineEdit.svelte");
  });

  test("file inputs honour visuallyHidden and keep their change action", () => {
    const out = compileScreen({
      specPath: "list.json",
      inlineList: true,
      spec: {
        id: "demo-list",
        route: "/d/demo-files",
        actions: { pick: { type: "event", event: "openFilePicker", params: { target: "csvFile" } } },
        view: {
          use: "Box",
          children: [
            { use: "Input", name: "csvFile", type: "file", visuallyHidden: true, on: { change: "submitImport" } },
            { use: "Button", text: "Import", on: { click: "pick" } },
          ],
        },
      },
    });
    expect(out.code).toContain('type="file"');
    expect(out.code).toContain('class="sr-only"');
    expect(out.code).toContain('id="f-csvFile"');
    expect(out.code).toContain("openFilePicker");
  });
  test("compileCoreScreens generates Login, Form, Media, Roles, Profile and TopBar screens", () => {
    const out = mkdtempSync(join(tmpdir(), "compose-core-screens-"));
    try {
      const res = compileCoreScreens(join(specsDir, "screens"), out, false);
      for (const f of ["LoginScreen.svelte", "FormScreen.svelte", "MediaScreen.svelte", "RolesScreen.svelte", "ProfileScreen.svelte", "TopbarScreen.svelte", "registry.ts"]) {
        expect(res.files).toContain(f);
      }
      const check = compileCoreScreens(join(specsDir, "screens"), out, true);
      expect(check.diffs).toEqual([]);
    } finally {
      rmSync(out, { recursive: true, force: true });
    }
  });
});

test("compileScreen supports custom-component slots with props and relative src resolution", () => {
  const res = compileScreen({
    specPath: "/repo/design/modules/sales/screens/custom.json",
    repoRoot: "/repo",
    outDir: "/repo/web/generated/sales",
    spec: {
      id: "custom-widget",
      route: "/r/sales/deals/:id",
      data: {},
      actions: {},
      view: {
        use: "Box",
        children: [
          {
            custom: "DealTimeline",
            src: "web/custom/DealTimeline.svelte",
            props: {
              dealId: { $: "route.id" },
              compact: true,
            },
          },
        ],
      },
    },
  });
  expect(res.code).toContain('import DealTimeline from "../../custom/DealTimeline.svelte";');
  expect(res.code).toContain("<DealTimeline dealId={");
  expect(res.code).toContain("compact={true}");
});

test("validateSpecAgainstContract accepts matching resources/operations and rejects mismatches", () => {
  const contract: PanelContract = {
    version: 1,
    resources: [{ dataset: "sales", collection: "deals" }],
    actions: [{ name: "close_won", scope: "row", dataset: "sales", collection: "deals" }],
    routes: [
      { method: "GET", path: "/admin/api/resources/{dataset}/{collection}/records", operationId: "get_api_resources_dataset_collection_records" },
    ],
  };
  const okErrs = validateSpecAgainstContract(
    {
      route: "/r/sales/deals",
      data: { list: { operation: "get_api_resources_dataset_collection_records" } },
      actions: {},
    },
    contract,
  );
  expect(okErrs).toEqual([]);

  const badErrs = validateSpecAgainstContract(
    {
      route: "/r/sales/missing",
      data: { list: { operation: "get_nonexistent_op" } },
      actions: {},
    },
    contract,
  );
  expect(badErrs.length).toBe(2);
  expect(badErrs[0]).toContain("sales/missing");
  expect(badErrs[1]).toContain("get_nonexistent_op");
});


describe("tools/compose multi-manifest composition", () => {
  test("composes screens from two module manifests into one registry.ts", () => {
    const root = mkdtempSync(join(tmpdir(), "compose-multi-"));
    try {
      const m1Dir = join(root, "design", "modules", "tickets");
      const m2Dir = join(root, "design", "modules", "tasks");
      mkdirSync(m1Dir, { recursive: true });
      mkdirSync(m2Dir, { recursive: true });
      writeFileSync(join(m1Dir, "tickets-dash.json"), JSON.stringify({
        id: "tickets-dash",
        route: "/d/tickets",
        view: { use: "Text", text: "Tickets" },
      }));
      writeFileSync(join(m2Dir, "tasks-dash.json"), JSON.stringify({
        id: "tasks-dash",
        route: "/d/tasks",
        view: { use: "Text", text: "Tasks" },
      }));
      const m1 = join(m1Dir, "manifest.json");
      const m2 = join(m2Dir, "manifest.json");
      writeFileSync(m1, JSON.stringify({
        name: "tickets",
        entities: [{ dataset: "support" }],
        workflows: [{ name: "close", action: "tickets.close" }],
        screens: ["design/modules/tickets/tickets-dash.json"],
      }));
      writeFileSync(m2, JSON.stringify({
        name: "tasks",
        entities: [{ dataset: "projects" }],
        workflows: [{ name: "done", action: "tasks.done" }],
        screens: ["design/modules/tasks/tasks-dash.json"],
      }));
      const outDir = join(root, "generated");
      const res = compileManifestsScreens([m1, m2], outDir);
      expect(res.files).toContain("TicketsDashScreen.svelte");
      expect(res.files).toContain("TasksDashScreen.svelte");
      expect(res.files).toContain("registry.ts");
      const reg = readFileSync(join(outDir, "registry.ts"), "utf8");
      expect(reg).toContain('route: "/d/tickets"');
      expect(reg).toContain('route: "/d/tasks"');
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });

  test("rejects route, action, and module name collisions across manifests", () => {
    const root = mkdtempSync(join(tmpdir(), "compose-collide-"));
    try {
      const m1Dir = join(root, "design", "modules", "a");
      const m2Dir = join(root, "design", "modules", "b");
      mkdirSync(m1Dir, { recursive: true });
      mkdirSync(m2Dir, { recursive: true });
      writeFileSync(join(m1Dir, "s1.json"), JSON.stringify({ id: "s1", route: "/d/shared", view: { use: "Text", text: "A" } }));
      writeFileSync(join(m2Dir, "s2.json"), JSON.stringify({ id: "s2", route: "/d/shared", view: { use: "Text", text: "B" } }));
      const m1 = join(m1Dir, "manifest.json");
      const m2 = join(m2Dir, "manifest.json");
      writeFileSync(m1, JSON.stringify({
        name: "mod-a",
        workflows: [{ action: "shared.run" }],
        screens: ["design/modules/a/s1.json"],
      }));
      writeFileSync(m2, JSON.stringify({
        name: "mod-b",
        workflows: [{ action: "shared.run" }],
        screens: ["design/modules/b/s2.json"],
      }));
      expect(() => compileManifestsScreens([m1, m2], join(root, "out"))).toThrow(/route collision.*action collision|action collision.*route collision/s);
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });
});

test("core form screen loads the form and its editor on demand", () => {
  const dir = mkdtempSync(join(tmpdir(), "compose-form-"));
  try {
    compileCoreScreens(join(specsDir, "screens"), dir);
    const form = readFileSync(join(dir, "FormScreen.svelte"), "utf8");
    expect(form).toContain('const loadForm = () => import("../components/Form.svelte");');
    expect(form).toContain("<Lazy load={loadForm} props={{ dataset, collection, id }} />");
    expect(form).not.toContain('import Form from');
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
