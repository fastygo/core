import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, fireEvent, cleanup, waitFor } from "@testing-library/svelte";
import PasswordConfirmation from "./components/PasswordConfirmation.svelte";
import { api, setTenantReads } from "./lib/api";

describe("Password confirmation", () => {
  let confirmed = false;
  let limit = false;
  let calls: string[] = [];
  const json = (status: number, body: unknown) =>
    new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

  beforeEach(() => {
    confirmed = false;
    limit = false;
    calls = [];
    setTenantReads("one");
    HTMLDialogElement.prototype.showModal = function () { this.open = true; };
    HTMLDialogElement.prototype.close = function () { this.open = false; };
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
      const path = String(url);
      calls.push(path);
      if (path.endsWith("/auth/confirm")) {
        if (limit) return json(429, { error: { code: "confirmation_rate_limited", message: "Too many attempts" } });
        if (JSON.parse(String(init.body)).password !== "admin@123")
          return json(401, { error: { code: "invalid_credentials", message: "Invalid password." } });
        confirmed = true;
        return json(200, { confirmed: true });
      }
      if (!confirmed) return json(403, { error: { code: "password_confirmation_required", message: "Confirm your password" } });
      return json(200, { ok: true });
    }));
  });

  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    setTenantReads("");
  });

  async function submit(container: HTMLElement, password: string) {
    await fireEvent.input(container.querySelector("#password-confirmation-input") as HTMLInputElement, { target: { value: password } });
    await fireEvent.submit(container.querySelector("#password-confirmation-form") as HTMLFormElement);
  }

  it("asks once for concurrent actions and retries after the correct password", async () => {
    const { container } = render(PasswordConfirmation);
    const a = api("/settings", { method: "PATCH", json: { values: {} } });
    const b = api("/plugins/mcp/keys", { method: "POST", json: { name: "x" } });
    await waitFor(() => expect(container.querySelector("dialog[open]")).not.toBeNull());

    await submit(container, "wrong");
    await waitFor(() => expect(container.querySelector('[role="alert"]')?.textContent).toBe("Incorrect password."));
    await submit(container, "admin@123");
    await expect(a).resolves.toEqual({ ok: true });
    await expect(b).resolves.toEqual({ ok: true });
    expect(calls.filter((c) => c.endsWith("/settings"))).toHaveLength(2);
    expect(calls.filter((c) => c.endsWith("/auth/confirm"))).toHaveLength(2);
    await waitFor(() => expect(container.querySelector("dialog")).toBeNull());
  });

  it("shows rate limiting and does not retry a cancelled action", async () => {
    const { container } = render(PasswordConfirmation);
    const a = api("/settings", { method: "PATCH", json: {} });
    const rejected = expect(a).rejects.toMatchObject({ code: "password_confirmation_required" });
    await waitFor(() => expect(container.querySelector("dialog[open]")).not.toBeNull());
    limit = true;
    await submit(container, "admin@123");
    await waitFor(() => expect(container.querySelector('[role="alert"]')?.textContent).toBe("Too many attempts. Try again later."));
    await fireEvent.click(container.querySelector('button[type="button"]') as HTMLButtonElement);
    await rejected;
    expect(calls.filter((c) => c.endsWith("/settings"))).toHaveLength(1);
  });

  it("does not retry an action after the tenant changes", async () => {
    const { container } = render(PasswordConfirmation);
    const a = api("/settings", { method: "PATCH", json: {} });
    const rejected = expect(a).rejects.toMatchObject({ code: "password_confirmation_required" });
    await waitFor(() => expect(container.querySelector("dialog[open]")).not.toBeNull());
    setTenantReads("two");
    await submit(container, "admin@123");
    await rejected;
    expect(calls.filter((c) => c.endsWith("/settings"))).toHaveLength(1);
  });
});
