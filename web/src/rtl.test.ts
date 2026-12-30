import { afterEach, describe, expect, it } from "vitest";
import { cleanup, fireEvent, render } from "@testing-library/svelte";
import Lightbox from "./components/Lightbox.svelte";
import Cell from "./components/Cell.svelte";
import { setLocale } from "./lib/state.svelte";

afterEach(() => {
  cleanup();
  document.documentElement.setAttribute("dir", "ltr");
  localStorage.clear();
  setLocale("en");
});

describe("RTL layout", () => {
  it("mirrors lightbox navigation when dir is rtl", async () => {
    if (!HTMLDialogElement.prototype.showModal) {
      HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); };
      HTMLDialogElement.prototype.close = function () { this.removeAttribute("open"); };
    }
    document.documentElement.setAttribute("dir", "rtl");
    const view = render(Lightbox, { props: { items: ["a.png", "b.png", "c.png"], current: "a.png", onclose: () => {} } });
    await fireEvent.keyDown(window, { key: "ArrowLeft" });
    expect(view.container.querySelector(".lightbox-head")?.textContent).toContain("2 / 3");
    await fireEvent.keyDown(window, { key: "ArrowRight" });
    expect(view.container.querySelector(".lightbox-head")?.textContent).toContain("1 / 3");

    document.documentElement.setAttribute("dir", "ltr");
    await fireEvent.keyDown(window, { key: "ArrowRight" });
    expect(view.container.querySelector(".lightbox-head")?.textContent).toContain("2 / 3");
  });

  it("keeps phones and emails left-to-right inside an RTL page", () => {
    document.documentElement.setAttribute("dir", "rtl");
    for (const [name, value] of [["phone", "+1 555 0100"], ["email", "user@example.test"]]) {
      const view = render(Cell, {
        props: {
          row: { id: "1", data: { [name]: value } } as any,
          field: { name, label: name, type: name === "email" ? "email" : "string", control: "text", column: "text" } as any,
          dataset: "demo",
        },
      });
      const bdi = view.container.querySelector('bdi[dir="ltr"]');
      expect(bdi?.textContent).toContain(value);
      view.unmount();
    }
  });

  it("sets left-to-right layout for en and ru", () => {
    for (const locale of ["en", "ru"] as const) {
      setLocale(locale);
      expect(document.documentElement.lang).toBe(locale);
      expect(document.documentElement.dir).toBe("ltr");
    }
  });
});
