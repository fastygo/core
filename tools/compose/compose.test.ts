import { describe, expect, test } from "bun:test";
import { resolve } from "node:path";
import { generateDesignCss } from "./design-css";
import { compileScreen } from "./svelte-emitter";

const specsDir = resolve(import.meta.dir, "../../packages/specs");

describe("tools/compose design-css", () => {
  const css = generateDesignCss(specsDir);

  test("emits dialog/sheet backdrop from color.overlay token", () => {
    expect(css).toContain("dialog::backdrop");
    expect(css).toContain("background: var(--overlay);");
  });

  test("emits page padding 32/16 and card padding 24/16 per density.json", () => {
    expect(css).toContain("--density-page-padding-desktop: 32px;");
    expect(css).toContain("--density-page-padding: 16px;");
    expect(css).toContain("--density-card-padding: 24px;");
    expect(css).toContain("--density-card-padding: 16px;");
    expect(css).toContain(':root[data-density="compact"]');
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
  test("compiles a v2 screen spec with when, each, Table, and money formatting", () => {
    const out = compileScreen({
      specPath: "sample-list.json",
      spec: {
        specVersion: 2,
        kind: "screen",
        id: "sample-list",
        route: "/r/demo/items",
        title: { t: "sample.title" },
        data: {
          items: {
            operation: "get_api_resources_dataset_collection_records",
            params: { dataset: { $: "demo.dataset" }, collection: "items" },
          },
        },
        actions: {
          openItem: { type: "navigate", route: "/r/demo/items/:id", params: { id: { $: "item.id" } } },
        },
        view: {
          use: "Box",
          props: { direction: "column", gap: 4 },
          children: [
            {
              when: { $: "items.loading" },
              then: { use: "Skeleton", variant: "table" },
              else: {
                use: "Table",
                slots: {
                  header: [{ use: "Text", text: { t: "col.amount" }, align: "right" }],
                  body: {
                    each: { $: "items.records" },
                    as: "item",
                    key: "id",
                    do: {
                      use: "Link",
                      label: { $: "item.data.amount" }, format: "money", currencyField: "item.data.currency",
                      on: { click: "openItem" },
                    },
                  },
                },
              },
            },
          ],
        },
      },
      i18n: { en: { "sample.title": "Items", "col.title": "Title", "col.amount": "Amount" } },
    });
    expect(out.fileName).toBe("SampleListScreen.svelte");
    expect(out.componentName).toBe("SampleListScreen");
    expect(out.code).toContain("createScreenRuntime");
    expect(out.code).toContain("fmtSpecValue");
    expect(out.code).toContain("skeleton-table");
    expect(out.code).toContain("openItem");
  });
});
