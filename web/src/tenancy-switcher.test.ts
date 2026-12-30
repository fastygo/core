import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, waitFor } from "@testing-library/svelte";
import { tick } from "svelte";
import App from "./App.svelte";
import Sidebar from "./components/Sidebar.svelte";
import { app, loadMeta } from "./lib/state.svelte";
import { router } from "./lib/router.svelte";

const tenants = [{ id: "default", name: "Acme HQ" }, { id: "acme-eu", name: "Acme Europe" }];

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function mockServer(opts: { failSwitch?: boolean; failMetaAfterSwitch?: boolean; hold?: Promise<void>; holdViews?: Promise<void> } = {}) {
  let active = tenants[0];
  const calls: { path: string; tenant: string; status: number; signal?: AbortSignal | null }[] = [];
  vi.stubGlobal("fetch", vi.fn(async (input: string, init?: RequestInit) => {
    const path = String(input).replace(/^\/admin\/api/, "");
    const me = { user: { id: "admin", username: "admin", name: "Admin", role: "admin" }, csrf: "tok", impersonator: "", can: {} };
    let status = 200;
    let body: unknown = {};
    if (path === "/tenant") {
      if (opts.hold) await opts.hold;
      if (opts.failSwitch) {
        status = 500;
        body = { error: { code: "internal", message: "Switch failed" } };
      } else {
        const id = JSON.parse(String(init?.body)).id;
        if (opts.holdViews || !opts.failMetaAfterSwitch || id === "default") active = tenants.find((x) => x.id === id)!;
        else active = tenants.find((x) => x.id === id)!;
        body = { tenant: active };
      }
    } else if (path === "/meta") {
      if (opts.failMetaAfterSwitch && active.id === "acme-eu") {
        status = 500;
        body = { error: { code: "internal", message: "Metadata failed" } };
      } else {
        body = {
          brand: "Adminity", dev: true, plugins: [], trash: {}, me,
          resources: [{ dataset: active.id === "default" ? "sales" : "sales_eu", collection: "deals", label: "Deals", singular: "Deal", icon: "database", titleField: "title", fields: [] }],
          tenancy: { label: "Workspace", current: active, tenants },
        };
      }
    } else if (path === "/auth/me") {
      body = me;
    } else if (path.startsWith("/resources/sales/") || path.startsWith("/views?resource=sales%2F")) {
      if (active.id !== "default") {
        status = 404;
        body = { error: { code: "not_found", message: "Not found." } };
      } else if (path.startsWith("/views")) {
        if (opts.holdViews) await opts.holdViews;
        body = { views: [] };
      } else {
        body = { resource: { dataset: "sales", collection: "deals", label: "Deals", singular: "Deal", titleField: "title", fields: [] }, records: [] };
      }
    } else if (path === "/dashboard") {
      body = { stats: [], labels: [], series: {}, breakdown: [], activity: [] };
    } else if (path === "/notifications") {
      body = { notifications: [], unread: 0 };
    }
    calls.push({ path, tenant: active.id, status, signal: init?.signal });
    return json(body, status);
  }));
  return { calls, active: () => active.id };
}

beforeEach(() => {
  cleanup();
  vi.stubGlobal("matchMedia", vi.fn(() => ({ matches: true, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} })));
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  vi.spyOn(window, "scrollTo").mockImplementation(() => {});
  history.replaceState({}, "", "/admin/");
  router.path = "/";
  router.search = "";
  app.ready = false;
  app.tenancy = null;
  app.tenantSeq = 0;
  app.resources = [];
  app.plugins = [];
  app.me = null;
  app.toasts = [];
  app.locale = "en";
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function mountSidebar() {
  const view = render(Sidebar, { props: { onnavigate: vi.fn() } });
  const trigger = view.getByRole("button", { name: /^Workspace/ }) as HTMLButtonElement;
  return { view, trigger };
}

describe("tenant switcher regression", () => {
  it("keeps the previous tenant and data and shows an error toast when switching returns 500", async () => {
    const server = mockServer({ failSwitch: true });
    await loadMeta();
    const { view, trigger } = await mountSidebar();
    expect(view.container.querySelector("select")).toBeNull();
    await fireEvent.click(trigger);
    await fireEvent.click(view.getByRole("menuitemradio", { name: "Acme Europe" }));
    await waitFor(() => expect(app.toasts.some((x) => x.error && x.text === "Switch failed")).toBe(true));
    expect(app.tenancy?.current.id).toBe("default");
    expect(app.resources[0].dataset).toBe("sales");
    expect(trigger.textContent).toContain("Acme HQ");
    expect(app.tenantSeq).toBe(0);
    expect(server.active()).toBe("default");
    await fireEvent.click(trigger);
    expect(view.getByRole("menuitemradio", { name: "Acme HQ" }).getAttribute("aria-checked")).toBe("true");
  });

  it("rolls back the server session if reloading metadata fails", async () => {
    const server = mockServer({ failMetaAfterSwitch: true });
    await loadMeta();
    const { view, trigger } = await mountSidebar();
    await fireEvent.click(trigger);
    await fireEvent.click(view.getByRole("menuitemradio", { name: "Acme Europe" }));
    await waitFor(() => expect(app.toasts.some((x) => x.error && x.text === "Metadata failed")).toBe(true));
    expect(server.active()).toBe("default");
    expect(trigger.textContent).toContain("Acme HQ");
    expect(app.resources[0].dataset).toBe("sales");
  });

  it("marks the trigger busy with a spinner and keeps its focus during and after switching", async () => {
    let release!: () => void;
    const hold = new Promise<void>((r) => (release = r));
    const server = mockServer({ hold });
    await loadMeta();
    const { view, trigger } = await mountSidebar();
    trigger.focus();
    await fireEvent.click(trigger);
    await fireEvent.click(view.getByRole("menuitemradio", { name: "Acme Europe" }));
    await waitFor(() => expect(trigger.getAttribute("aria-busy")).toBe("true"));
    expect(trigger.disabled).toBe(false);
    expect(trigger.querySelector(".tenant-spinner")).not.toBeNull();
    expect(document.activeElement).toBe(trigger);
    release();
    await waitFor(() => expect(trigger.getAttribute("aria-busy")).toBe("false"));
    expect(trigger.querySelector(".tenant-spinner")).toBeNull();
    expect(trigger.textContent).toContain("Acme Europe");
    expect(server.active()).toBe("acme-eu");
    expect(document.activeElement).toBe(trigger);
  });

  it("opens with ArrowDown without switching and closes with Escape", async () => {
    const server = mockServer();
    await loadMeta();
    const { view, trigger } = await mountSidebar();
    trigger.focus();
    await fireEvent.keyDown(trigger, { key: "ArrowDown" });
    const menu = await view.findByRole("menu");
    expect(trigger.getAttribute("aria-expanded")).toBe("true");
    expect(server.calls.filter((c) => c.path === "/tenant")).toHaveLength(0);
    const first = view.getByRole("menuitemradio", { name: "Acme HQ" });
    const second = view.getByRole("menuitemradio", { name: "Acme Europe" });
    await waitFor(() => expect(document.activeElement).toBe(first));
    await fireEvent.keyDown(first, { key: "ArrowDown" });
    expect(document.activeElement).toBe(second);
    await fireEvent.keyDown(menu, { key: "Escape" });
    expect(view.queryByRole("menu")).toBeNull();
    expect(document.activeElement).toBe(trigger);
    expect(server.active()).toBe("default");
  });

  it("navigates home before remounting and makes no request for the old tenant's resource", async () => {
    const server = mockServer();
    history.replaceState({}, "", "/admin/r/sales/deals?trash=1");
    router.path = "/r/sales/deals";
    router.search = "?trash=1";
    app.ready = false;
    const view = render(App);
    await waitFor(() => expect(view.container.querySelector(".sidebar .tenant-switch")).not.toBeNull());
    await waitFor(() => expect(server.calls.some((c) => c.path.startsWith("/resources/sales/"))).toBe(true));
    const trigger = view.container.querySelector(".sidebar .tenant-trigger") as HTMLButtonElement;
    await fireEvent.click(trigger);
    const item = view.container.querySelector('.sidebar [role="menuitemradio"][data-tenant="acme-eu"]') as HTMLButtonElement;
    expect(item).not.toBeNull();
    await fireEvent.click(item);
    await waitFor(() => expect(app.tenancy?.current.id).toBe("acme-eu"));
    await tick();
    await waitFor(() => expect(server.calls.some((c) => c.path === "/dashboard" && c.tenant === "acme-eu")).toBe(true));
    expect(router.path).toBe("/");
    expect(server.calls.filter((c) => c.status === 404)).toEqual([]);
    expect(view.container.textContent).not.toContain("Not found.");
  });

  it("aborts in-flight requests from the old tenant", async () => {
    let release!: () => void;
    const holdViews = new Promise<void>((r) => (release = r));
    const server = mockServer({ holdViews });
    history.replaceState({}, "", "/admin/r/sales/deals");
    router.path = "/r/sales/deals";
    const view = render(App);
    await waitFor(() => expect(view.container.querySelector(".sidebar .tenant-trigger")).not.toBeNull());
    await waitFor(() => expect(server.calls.some((c) => c.path.startsWith("/resources/sales/"))).toBe(true));
    const f = vi.mocked(fetch);
    const pending = f.mock.calls.find(([u]) => String(u).includes("/views?resource=sales%2F"));
    expect(pending).toBeDefined();
    await fireEvent.click(view.container.querySelector(".sidebar .tenant-trigger")!);
    const item = view.container.querySelector('.sidebar [role="menuitemradio"][data-tenant="acme-eu"]');
    expect(item).not.toBeNull();
    await fireEvent.click(item!);
    await waitFor(() => expect(app.tenancy?.current.id).toBe("acme-eu"));
    expect(pending![1]?.signal?.aborted).toBe(true);
    release();
  });
});
