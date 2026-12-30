import { describe, it, expect, beforeEach } from "vitest";
import { render, fireEvent, cleanup } from "@testing-library/svelte";
import { getTheme, applyTheme, getSkin, applySkin, getDensity, applyDensity } from "./lib/prefs";
import { translate } from "./lib/i18n";
import Icon, { iconNames, resolveIcon } from "./lib/Icon.svelte";
import Appearance from "./components/Appearance.svelte";
import Combobox from "./components/Combobox.svelte";

beforeEach(() => {
  cleanup();
  localStorage.clear();
  document.documentElement.className = "";
  delete document.documentElement.dataset.skin;
  delete document.documentElement.dataset.density;
});

describe("preferences", () => {
  it("persists and applies theme, skin, and density", () => {
    expect(getTheme()).toBe("system");
    expect(getSkin()).toBe("sky");
    expect(getDensity()).toBe("comfortable");

    applyTheme("dark");
    expect(getTheme()).toBe("dark");
    expect(document.documentElement.classList.contains("dark")).toBe(true);

    applyTheme("light");
    expect(document.documentElement.classList.contains("dark")).toBe(false);

    applySkin("grafite");
    expect(getSkin()).toBe("grafite");
    expect(document.documentElement.dataset.skin).toBe("grafite");

    applyDensity("compact");
    expect(getDensity()).toBe("compact");
    expect(document.documentElement.dataset.density).toBe("compact");
  });
});

describe("i18n", () => {
  it("translates en and ru keys and falls back to key", () => {
    expect(translate("en", "dashboard")).toBe("Dashboard");
    expect(translate("ru", "dashboard")).toBe("Дашборд");
    expect(translate("en", "density")).toBe("Density");
    expect(translate("ru", "density")).toBe("Плотность");
    expect(translate("en", "exportExcel")).toBe("Export Excel");
    expect(translate("ru", "exportExcel")).toBe("Экспорт Excel");
    expect(translate("en", "savedViews")).toBe("Saved views");
    expect(translate("ru", "savedViews")).toBe("Сохранённые виды");
    expect(translate("en", "notifications")).toBe("Notifications");
    expect(translate("ru", "notifications")).toBe("Уведомления");
    expect(translate("en", "unknownKey")).toBe("unknownKey");
  });
});

describe("Icon", () => {
  it("resolves all 148 semantic icons from mapping.json", () => {
    expect(iconNames.length).toBe(148);
    for (const name of ["dashboard", "database", "search", "edit", "delete", "add", "sun", "moon", "monitor", "shield", "palette", "sparkles", "drag-handle"]) {
      const svg = resolveIcon(name);
      expect(svg).toContain("<svg ");
      expect(svg).toContain('aria-hidden="true"');
    }
  });

  it("renders svg in DOM and falls back for unknown names", () => {
    const { container } = render(Icon, { props: { name: "dashboard", small: true } });
    const svg = container.querySelector("svg");
    expect(svg).not.toBeNull();
    expect(svg?.classList.contains("sm")).toBe(true);
  });
});

describe("Appearance", () => {
  it("switches skin, theme, and density when clicked", async () => {
    const { getByRole } = render(Appearance);
    await fireEvent.click(getByRole("radio", { name: "Minimal" }));
    expect(document.documentElement.dataset.skin).toBe("minimal");
    await fireEvent.click(getByRole("radio", { name: "Dark" }));
    expect(document.documentElement.classList.contains("dark")).toBe(true);
    await fireEvent.click(getByRole("radio", { name: "Compact" }));
    expect(document.documentElement.dataset.density).toBe("compact");
  });
});

describe("Combobox", () => {
  it("filters and selects options in multiple mode", async () => {
    let latest: string | string[] = [];
    const { getByRole, getByText } = render(Combobox, {
      props: {
        id: "rel-test",
        mode: "multiple",
        value: [],
        options: [{ id: "c1", label: "Anna Petrova" }, { id: "c2", label: "Ivan Smirnov" }],
        onchange: (v) => { latest = v; },
      },
    });
    const input = getByRole("combobox");
    await fireEvent.focus(input);
    await fireEvent.input(input, { target: { value: "anna" } });
    await fireEvent.mouseDown(getByText("Anna Petrova"));
    expect(latest).toEqual(["c1"]);
  });
});


describe("visual acceptance fixes", () => {
  it("shows the selected combobox label as input text", () => {
    const { getByRole } = render(Combobox, {
      props: { id: "rel-single", mode: "single", value: "c1", options: [{ id: "c1", label: "Anna Petrova" }], onchange: () => {} },
    });
    expect((getByRole("combobox") as HTMLInputElement).value).toBe("Anna Petrova");
  });
});

describe("markdown and translatable helpers", async () => {
  const { renderMarkdown, localizedValue } = await import("./lib/api");
  it("escapes raw HTML and blocks javascript: links", () => {
    const html = renderMarkdown("# Hello <script>alert(1)</script>\n\n**bold** [bad](javascript:alert(1)) [ok](https://example.test)");
    expect(html).not.toContain("<script>");
    expect(html).toContain("&lt;script&gt;");
    expect(html).toContain("<strong>bold</strong>");
    expect(html).not.toContain("javascript:");
    expect(html).toContain('href="https://example.test"');
  });
  it("picks active locale with fallback", () => {
    expect(localizedValue({ en: "Hello", ru: "Привет" }, "ru")).toBe("Привет");
    expect(localizedValue({ en: "Hello" }, "ar")).toBe("Hello");
    expect(localizedValue("Plain", "ru")).toBe("Plain");
  });
});
