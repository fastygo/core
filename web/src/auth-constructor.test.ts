import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, fireEvent, cleanup, waitFor } from "@testing-library/svelte";
import AuthConstructor from "./components/AuthConstructor.svelte";
import { app } from "./lib/state.svelte";
import schema from "../../panel/authschema/auth.config.schema.json";

const defaults = {
  version: 1,
  login: { identifier: "emailOrName" },
  remember: { enabled: true, lifetimeDays: 400 },
  throttle: { loginPerMinute: 5, twoFactorPerMinute: 5 },
  passwordConfirmation: { withinMinutes: 180 },
  idleTimeout: { minutes: 0 },
  devSeed: { enabled: false },
  twoFactor: { enabled: false },
  emailVerification: { enabled: false, linkLifetimeMinutes: 60 },
  passwordReset: { enabled: false, linkLifetimeMinutes: 60 },
  apiTokens: { enabled: true, defaultScopes: ["records.read"], defaultExpiryDays: 0, tenantColumn: false, revokedColumn: false },
  session: { driver: "cookie", lifetimeMinutes: 120, expireOnClose: false },
  hash: { driver: "bcrypt", rounds: 12 },
  social: { providers: [], linkByVerifiedEmail: false },
};

describe("Auth constructor", () => {
  let calls: { path: string; method: string; body: any }[] = [];

  beforeEach(() => {
    cleanup();
    calls = [];
    app.me = { user: { id: "1", username: "admin", name: "Admin", role: "admin" }, csrf: "t", impersonator: "", can: { admin: ["roles"] } };
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit = {}) => {
      const path = String(url);
      const method = init.method ?? "GET";
      const body = init.body ? JSON.parse(String(init.body)) : null;
      calls.push({ path, method, body });
      const json = (status: number, data: unknown) => new Response(JSON.stringify(data), { status, headers: { "Content-Type": "application/json" } });
      if (path.endsWith("/auth-constructor") && method === "GET") return json(200, { schema, config: defaults, stored: false });
      if (path.endsWith("/auth-constructor/export")) {
        const idle = body?.idleTimeout?.minutes ?? 0;
        return json(200, {
          tree: { "auth.config.json": "idle " + idle + "\n", "auth.export.json": "{}\n" },
          paths: ["auth.config.json", "auth.export.json"],
          manifest: { configSha256: "abc", screens: ["login", "profile"], files: [{ path: "auth.config.json", sha256: "def", bytes: 8 }] },
        });
      }
      if (path.endsWith("/auth-constructor") && method === "PUT") return json(200, { config: body, stored: true });
      return json(404, { error: { code: "not_found", message: "Not found" } });
    }));
  });
  afterEach(() => vi.unstubAllGlobals());

  it("renders schema sections, updates the preview and saves", async () => {
    const view = render(AuthConstructor);
    await waitFor(() => expect(view.container.querySelector('[data-auth-section="social"]')).toBeTruthy());
    for (const s of ["login", "remember", "throttle", "passwordConfirmation", "idleTimeout", "twoFactor", "emailVerification", "passwordReset", "apiTokens", "session", "hash", "social"]) {
      expect(view.container.querySelector('[data-auth-section="' + s + '"]'), s).toBeTruthy();
    }
    await waitFor(() => expect(view.container.querySelector("[data-auth-manifest]")).toBeTruthy());
    expect(view.container.querySelector("[data-auth-config-sha]")?.textContent).toBe("abc");

    const idle = view.container.querySelector('[data-auth-field="idleTimeout.minutes"]') as HTMLInputElement;
    await fireEvent.input(idle, { target: { value: "15" } });
    await waitFor(() => expect(view.container.querySelector('[data-auth-file-content="auth.config.json"]')?.textContent).toContain("idle 15"));

    await fireEvent.click(view.container.querySelector("[data-auth-save]")!);
    await waitFor(() => expect(calls.some((c) => c.method === "PUT" && c.body?.idleTimeout?.minutes === 15)).toBe(true));
    await waitFor(() => expect(view.container.querySelector('[data-auth-stored="true"]')).toBeTruthy());
  });

  it("hides the form from non-admins", async () => {
    app.me = { user: { id: "2", username: "editor", name: "Editor", role: "editor" }, csrf: "t", impersonator: "", can: { admin: [] } };
    const view = render(AuthConstructor);
    await waitFor(() => expect(view.container.textContent).toContain("Only administrators"));
    expect(calls.length).toBe(0);
  });
});
