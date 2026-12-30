import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, fireEvent } from "@testing-library/svelte";
import Sidebar from "./components/Sidebar.svelte";
import { app, loadMeta, switchTenant } from "./lib/state.svelte";

function jsonResp(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("tenancy state and sidebar switcher", () => {
  beforeEach(() => {
    window.scrollTo = (() => {}) as typeof window.scrollTo;
    app.tenancy = null;
    app.tenantSeq = 0;
    app.resources = [];
    app.plugins = [];
    app.me = null;
  });

  it("loads tenancy from /meta and switches tenant via POST /tenant", async () => {
    let active = "default";
    const calls: string[] = [];
    vi.stubGlobal("fetch", vi.fn(async (input: string, init?: RequestInit) => {
      calls.push((init?.method ?? "GET") + " " + input);
      if (input.endsWith("/tenant")) {
        const body = JSON.parse(String(init?.body ?? "{}"));
        active = body.id;
        return jsonResp({ tenant: { id: active, name: "Acme Europe" } });
      }
      return jsonResp({
        brand: "Adminity",
        dev: true,
        resources: [{ dataset: active === "default" ? "sales" : "sales_eu", collection: "deals", label: "Deals", singular: "Deal", icon: "database", titleField: "title", fields: [] }],
        plugins: [],
        trash: {},
        tenancy: {
          label: "Workspace",
          current: active === "default" ? { id: "default", name: "Acme HQ" } : { id: "acme-eu", name: "Acme Europe" },
          tenants: [{ id: "default", name: "Acme HQ" }, { id: "acme-eu", name: "Acme Europe" }],
        },
        me: { user: { id: "dev:admin", username: "admin", name: "Admin", role: "admin" }, csrf: "tok", impersonator: "", can: {} },
      });
    }));

    await loadMeta();
    expect(app.tenancy?.current.id).toBe("default");
    expect(app.resources[0]?.dataset).toBe("sales");
    expect(app.tenantSeq).toBe(0);

    await switchTenant("acme-eu");
    expect(calls).toContain("POST /admin/api/tenant");
    expect(app.tenancy?.current.id).toBe("acme-eu");
    expect(app.resources[0]?.dataset).toBe("sales_eu");
    expect(app.tenantSeq).toBe(1);
    vi.unstubAllGlobals();
  });

  it("renders tenant dropdown in Sidebar and calls onnavigate after switching", async () => {
    let active = "default";
    vi.stubGlobal("fetch", vi.fn(async (input: string, init?: RequestInit) => {
      if (input.endsWith("/tenant")) {
        active = JSON.parse(String(init?.body ?? "{}")).id;
        return jsonResp({ tenant: { id: active, name: "Acme Europe" } });
      }
      return jsonResp({
        brand: "Adminity",
        dev: true,
        resources: [],
        plugins: [],
        trash: {},
        tenancy: {
          label: "Workspace",
          current: active === "default" ? { id: "default", name: "Acme HQ" } : { id: "acme-eu", name: "Acme Europe" },
          tenants: [{ id: "default", name: "Acme HQ" }, { id: "acme-eu", name: "Acme Europe" }],
        },
        me: { user: { id: "dev:admin", username: "admin", name: "Admin", role: "admin" }, csrf: "tok", impersonator: "", can: {} },
      });
    }));

    await loadMeta();
    vi.spyOn(window, "scrollTo").mockImplementation(() => {});
    const onnavigate = vi.fn();
    const view = render(Sidebar, { props: { onnavigate } });
    const trigger = view.getByRole("button", { name: /^Workspace/ });
    expect(trigger.textContent).toContain("Acme HQ");
    await fireEvent.click(trigger);
    expect(view.getAllByRole("menuitemradio").length).toBe(2);
    expect(view.getByRole("menuitemradio", { name: "Acme HQ" }).getAttribute("aria-checked")).toBe("true");

    await fireEvent.click(view.getByRole("menuitemradio", { name: "Acme Europe" }));
    await vi.waitFor(() => expect(onnavigate).toHaveBeenCalledTimes(1));
    expect(app.tenancy?.current.id).toBe("acme-eu");
    vi.unstubAllGlobals();
  });
});
