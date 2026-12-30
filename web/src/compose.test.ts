import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/svelte";
import History from "./components/History.svelte";
import DashboardWidget from "./components/DashboardWidget.svelte";
import Lightbox from "./components/Lightbox.svelte";
import { formatMoney } from "./lib/money";
import { localizeLabel } from "./lib/i18n";
import { generatedScreensEnabled, matchSpecRoute } from "./lib/compose";

describe("Phase 5 spec-driven components & P3 fixes", () => {
  it("History renders region landmark, column headers, and lock icon on redacted PII", () => {
    const { container } = render(History, {
      props: {
        state: "ready",
        entries: [
          {
            id: 1,
            at: "2026-12-30T10:00:00Z",
            actor: "admin",
            action: "updated",
            before: { email: { changed: true }, title: "Old" },
            after: { email: { changed: true }, title: "New" },
          },
        ],
      },
    });
    const region = screen.getByRole("region", { name: "History" });
    expect(region).toBeTruthy();
    const headers = Array.from(container.querySelectorAll("thead th")).map((th) => th.textContent);
    expect(headers).toEqual(["Field", "Before", "After", "Who", "When"]);
    expect(container.querySelectorAll(".pii-lock").length).toBeGreaterThanOrEqual(2);
    expect(container.querySelector(".sr-only")?.textContent).toBe("Redacted PII");
  });

  it("History renders skeleton rows while loading", () => {
    const { container } = render(History, { props: { state: "loading", entries: [] } });
    expect(container.querySelectorAll(".skeleton-table").length).toBe(3);
  });

  it("DashboardWidget renders region landmark, skeleton while loading, and chart-plot + swatches", () => {
    const loading = render(DashboardWidget, {
      props: { id: "w1", title: "Pipeline", variant: "chart", status: "loading" },
    });
    expect(loading.container.querySelector('[role="region"]')).toBeTruthy();
    expect(loading.container.querySelector(".skeleton-block")).toBeTruthy();
    loading.unmount();

    const ready = render(DashboardWidget, {
      props: {
        id: "w2",
        title: "By Stage",
        variant: "chart",
        status: "ready",
        buckets: [
          { key: "new", value: 10, text: "10" },
          { key: "won", value: 5, text: "5" },
        ],
      },
    });
    expect(ready.container.querySelector(".chart-plot svg")).toBeTruthy();
    expect(ready.container.querySelector(".chart-legend .swatch-1")).toBeTruthy();
    expect(ready.container.querySelector(".chart-legend .swatch-2")).toBeTruthy();
  });

  it("Lightbox Close button uses standard 40px button (no sm class)", () => {
    if (!HTMLDialogElement.prototype.showModal) {
      HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); };
      HTMLDialogElement.prototype.close = function () { this.removeAttribute("open"); };
    }
    const { container } = render(Lightbox, {
      props: { items: ["a.png"], current: "a.png", onclose: () => {} },
    });
    const closeBtn = container.querySelector(".lightbox-head button");
    expect(closeBtn).toBeTruthy();
    expect(closeBtn?.classList.contains("sm")).toBe(false);
  });

  it("formatMoney formats currency for en and ru", () => {
    expect(formatMoney(43200, "USD", "en-US")).toBe("$43,200.00");
    for (const currency of ["USD", "EUR", "RUB"]) {
      for (const locale of ["en", "ru"]) {
        expect(formatMoney(43200, currency, locale)).toBe(
          new Intl.NumberFormat(locale, { style: "currency", currency, currencyDisplay: "narrowSymbol" }).format(43200),
        );
      }
    }
    expect(formatMoney(43200, "RUB", "ru")).toContain("₽");
  });

  it("localizeLabel translates Done and Occurred at in ru", () => {
    expect(localizeLabel("en", "Done")).toBe("Done");
    expect(localizeLabel("en", "Occurred at")).toBe("Occurred at");
    expect(localizeLabel("ru", "Done")).toBe("Выполнено");
    expect(localizeLabel("ru", "Occurred at")).toBe("Дата события");
  });

  it("generatedScreensEnabled defaults to false and enables on ?gen=1", () => {
    expect(generatedScreensEnabled("")).toBe(false);
    expect(generatedScreensEnabled("?foo=1")).toBe(false);
    expect(generatedScreensEnabled("?gen=1")).toBe(true);
    expect(generatedScreensEnabled("?gen=0")).toBe(false);
  });

  it("matchSpecRoute matches static and parameterized routes", () => {
    const dummy = (() => null) as any;
    const routes = [
      { id: "list", route: "/r/demo/items", component: dummy },
      { id: "detail", route: "/r/demo/items/:id", component: dummy },
    ];
    expect(matchSpecRoute("/r/demo/items", routes)?.route.id).toBe("list");
    const m = matchSpecRoute("/r/demo/items/42", routes);
    expect(m?.route.id).toBe("detail");
    expect(m?.params.id).toBe("42");
    expect(matchSpecRoute("/r/demo/items/42/edit", routes)).toBeNull();
  });
});
