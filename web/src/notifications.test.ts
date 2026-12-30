import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { render, cleanup, waitFor } from "@testing-library/svelte";
import TopBar from "./components/TopBar.svelte";
import { app, type Me } from "./lib/state.svelte";

beforeEach(() => {
  cleanup();
  app.locale = "en";
  app.me = { user: { id: "1", name: "Admin", username: "admin", role: "admin" }, csrf: "", impersonating: "", can: {} } as unknown as Me;
});
afterEach(() => {
  cleanup();
  app.me = null;
  app.locale = "en";
  vi.unstubAllGlobals();
});

describe("notification button", () => {
  it.each([
    [0, "Notifications", null],
    [1, "Notifications, 1 unread", "1"],
    [12, "Notifications, 12 unread", "12"],
    [150, "Notifications, 150 unread", "99+"],
    ["99+", "Notifications, more than 99 unread", "99+"],
  ] as const)("announces unread count %s", async (unread, label, badge) => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ notifications: [], unread }), { status: 200, headers: { "Content-Type": "application/json" } })));
    const view = render(TopBar, { props: { onmenu: () => {}, onsearch: () => {} } });
    await waitFor(() => {
      expect(fetch).toHaveBeenCalled();
      expect(view.getByRole("button", { name: label })).toBeTruthy();
      if (badge !== null) expect(view.container.querySelector(".notif-badge")?.textContent).toBe(badge);
    });
    const el = view.container.querySelector(".notif-badge");
    if (badge === null) expect(el).toBeNull();
    else expect(el?.getAttribute("aria-hidden")).toBe("true");
  });
});
