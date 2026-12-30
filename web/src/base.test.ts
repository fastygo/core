import { afterEach, describe, expect, it, vi } from "vitest";

afterEach(() => {
  document.querySelector("base")?.remove();
  window.history.replaceState(null, "", "/");
  vi.unstubAllGlobals();
  vi.resetModules();
});

async function load(path: string, baseHref?: string) {
  window.history.replaceState(null, "", path);
  if (baseHref !== undefined) {
    const el = document.createElement("base");
    el.setAttribute("href", baseHref);
    document.head.prepend(el);
  }
  vi.resetModules();
  const api = await import("./lib/api");
  const { router } = await import("./lib/router.svelte");
  return { ...api, router };
}

describe("panel base path", () => {
  it("uses the complete nested path from the document base", async () => {
    const fetchMock = vi.fn(async () => new Response("{}", { headers: { "Content-Type": "application/json" } }));
    vi.stubGlobal("fetch", fetchMock);
    const m = await load("/a/b/admin/sales/contacts?trash=1", "/a/b/admin/");
    expect(m.base).toBe("/a/b/admin");
    expect(m.router.path).toBe("/sales/contacts");
    await m.api("/meta");
    expect(fetchMock).toHaveBeenCalledWith("/a/b/admin/api/meta", expect.anything());
  });

  it.each([
    ["/admin", "/admin/", "/admin"],
    ["/admin/", "/admin/", "/admin"],
    ["/a/b/admin", "/a/b/admin/", "/a/b/admin"],
    ["/", "/", ""],
  ])("reads %s with base %s", async (path, href, expected) => {
    expect((await load(path, href)).base).toBe(expected);
  });

  it("falls back to the first path segment without a base element", async () => {
    expect((await load("/admin/sales")).base).toBe("/admin");
  });
});
