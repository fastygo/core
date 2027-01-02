import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { createConfirmableAuthClient } from "./headless";
import { AuthError, createAuthClient, type AuthClient, type AuthClientOptions } from "./client";

interface Call {
  url: string;
  method: string;
  credentials: RequestCredentials | undefined;
  csrf: string | null;
  contentType: string | null;
  body: unknown;
}

function json(data: unknown, status = 200): Response {
  return new Response(JSON.stringify(data), {
    status,
    statusText: status === 200 ? "OK" : "Error",
    headers: { "Content-Type": "application/json" },
  });
}

function setup(
  responses: Array<Response | Error> = [],
  extra: Partial<AuthClientOptions> = {},
) {
  const calls: Call[] = [];
  let csrf = "initial";
  const client = createAuthClient({
    base: "/admin/",
    getCsrf: () => csrf,
    setCsrf: (token) => {
      csrf = token;
    },
    fetch: async (url, init) => {
      const headers = new Headers(init?.headers);
      calls.push({
        url,
        method: init?.method ?? "GET",
        credentials: init?.credentials,
        csrf: headers.get("X-CSRF-Token"),
        contentType: headers.get("Content-Type"),
        body: typeof init?.body === "string" ? JSON.parse(init.body) : undefined,
      });
      const next = responses.shift();
      if (next instanceof Error) throw next;
      return next ?? json({ ok: true });
    },
    ...extra,
  });
  return { client, calls, csrf: () => csrf };
}

const none = undefined;
const cases: Array<[string, (c: AuthClient) => Promise<unknown>, "GET" | "POST", string, unknown]> = [
  ["options", (c) => c.options(), "GET", "/auth/options", none],
  ["login", (c) => c.login({ username: "ann", password: "pw", remember: true }), "POST", "/auth/login", { username: "ann", password: "pw", remember: true }],
  ["login email", (c) => c.login({ email: "ann@example.com", password: "pw" }), "POST", "/auth/login", { email: "ann@example.com", password: "pw" }],
  ["logout", (c) => c.logout(), "POST", "/auth/logout", none],
  ["me", (c) => c.me(), "GET", "/auth/me", none],
  ["2FA code", (c) => c.twoFactorChallenge({ code: "123456" }), "POST", "/auth/two-factor-challenge", { code: "123456" }],
  ["2FA recovery", (c) => c.twoFactorChallenge({ recoveryCode: "recovery" }), "POST", "/auth/two-factor-challenge", { recoveryCode: "recovery" }],
  ["forgot", (c) => c.forgotPassword({ email: "ann@example.com" }), "POST", "/auth/forgot-password", { email: "ann@example.com" }],
  ["reset", (c) => c.resetPassword({ token: "tok", email: "ann@example.com", password: "new" }), "POST", "/auth/reset-password", { token: "tok", email: "ann@example.com", password: "new" }],
  ["confirm", (c) => c.confirmPassword({ password: "pw" }), "POST", "/auth/confirm", { password: "pw" }],
  ["password", (c) => c.changePassword({ currentPassword: "pw", newPassword: "new" }), "POST", "/profile/password", { currentPassword: "pw", newPassword: "new" }],
  ["email", (c) => c.changeEmail({ currentPassword: "pw", email: "ann@example.com" }), "POST", "/profile/email", { currentPassword: "pw", email: "ann@example.com" }],
  ["enable", (c) => c.enableTwoFactor(), "POST", "/profile/two-factor/enable", none],
  ["confirm 2FA", (c) => c.confirmTwoFactor({ code: "123456" }), "POST", "/profile/two-factor/confirm", { code: "123456" }],
  ["disable", (c) => c.disableTwoFactor(), "POST", "/profile/two-factor/disable", none],
  ["recovery codes", (c) => c.regenerateRecoveryCodes(), "POST", "/profile/two-factor/recovery-codes", none],
  ["social list", (c) => c.socialStatus(), "GET", "/profile/social", none],
  ["social connect", (c) => c.connectSocial("git hub/x"), "POST", "/profile/social/git%20hub%2Fx/connect", none],
  ["social disconnect", (c) => c.disconnectSocial(), "POST", "/profile/social/disconnect", none],
];

describe("endpoints", () => {
  test.each(cases)("%s", async (_name, call, method, path, body) => {
    const s = setup([json({ ok: true, csrf: "initial" })]);
    await call(s.client);
    expect(s.calls).toEqual([
      {
        url: "/admin/api" + path,
        method,
        credentials: "same-origin",
        csrf: method === "GET" ? null : "initial",
        contentType: body === undefined ? null : "application/json",
        body,
      },
    ]);
  });

  test("builds social sign-in navigation URLs and supports the root mount", () => {
    const s = setup();
    expect(s.client.socialLoginUrl("google")).toBe("/admin/api/auth/social/google/redirect");
    expect(s.calls).toHaveLength(0);
    const root = createAuthClient({ base: "", getCsrf: () => "", setCsrf: () => {} });
    expect(root.socialLoginUrl("a b")).toBe("/api/auth/social/a%20b/redirect");
  });

  test("returns the two-factor challenge", async () => {
    const s = setup([json({ twoFactorRequired: true }, 202)]);
    expect(await s.client.login({ username: "ann", password: "pw" })).toEqual({ twoFactorRequired: true });
    expect(s.csrf()).toBe("initial");
  });
});

describe("CSRF", () => {
  test("stores tokens from sign-in, me and password changes and clears them on logout", async () => {
    const user = { id: "1", username: "ann", name: "Ann", role: "user" };
    const s = setup([
      json({ user, csrf: "login" }),
      json({ user, csrf: "challenge" }),
      json({ user, csrf: "me" }),
      json({ ok: true, csrf: "changed" }),
      json({ ok: true, csrf: "" }),
      json({ ok: true }),
    ]);
    await s.client.login({ username: "ann", password: "pw" });
    expect(s.csrf()).toBe("login");
    await s.client.twoFactorChallenge({ code: "123456" });
    expect(s.csrf()).toBe("challenge");
    await s.client.me();
    expect(s.csrf()).toBe("me");
    await s.client.changePassword({ currentPassword: "pw", newPassword: "new" });
    expect(s.csrf()).toBe("changed");
    await s.client.changePassword({ currentPassword: "new", newPassword: "newer" });
    expect(s.calls[4]?.csrf).toBe("changed");
    expect(s.csrf()).toBe("changed");
    await s.client.logout();
    expect(s.csrf()).toBe("");
  });
});

describe("two-factor CSRF rotation", () => {
  const actions: Array<[string, string, (c: AuthClient) => Promise<unknown>, Record<string, unknown>]> = [
    ["confirm", "/profile/two-factor/confirm", (c) => c.confirmTwoFactor({ code: "123456" }), { ok: true, recoveryCodes: ["code-one"] }],
    ["disable", "/profile/two-factor/disable", (c) => c.disableTwoFactor(), { ok: true }],
  ];

  for (const [name, path, action, body] of actions) {
    for (const server of ["new", "old"] as const) {
      test(`2FA ${name} -> next write succeeds without a manual me() (${server} server)`, async () => {
        let csrf = "initial";
        let serverCsrf = "initial";
        const calls: string[] = [];
        const client = createAuthClient({
          base: "/admin",
          tenant: "org-a",
          getCsrf: () => csrf,
          setCsrf: (token) => {
            csrf = token;
          },
          fetch: async (url, init) => {
            const route = (init?.method ?? "GET") + " " + url.slice("/admin/api".length);
            calls.push(route);
            if (route === "GET /auth/me") {
              return json({ user: { id: "1", username: "ann", name: "Ann", role: "user" }, csrf: serverCsrf });
            }
            if (new Headers(init?.headers).get("X-CSRF-Token") !== serverCsrf) {
              return json({ error: { code: "csrf", message: "Missing or invalid CSRF token." } }, 403);
            }
            if (route === "POST " + path) {
              serverCsrf = "rotated";
              return json(server === "new" ? { ...body, csrf: serverCsrf } : body);
            }
            return json({ confirmed: true, expiresAt: "2030-01-01T00:00:00Z" });
          },
        });

        const result = await action(client);
        expect(result).toEqual(server === "new" ? { ...body, csrf: "rotated" } : body);
        expect(csrf).toBe("rotated");
        expect(await client.confirmPassword({ password: "pw" })).toEqual({
          confirmed: true,
          expiresAt: "2030-01-01T00:00:00Z",
        });
        expect(calls).toEqual([
          "POST " + path,
          ...(server === "old" ? ["GET /auth/me"] : []),
          "POST /auth/confirm",
        ]);
      });
    }

    test(`does not refresh after a failed 2FA ${name}`, async () => {
      const s = setup([json({ error: { code: "invalid_code", message: "Invalid code." } }, 422)]);
      await expect(action(s.client)).rejects.toMatchObject({ code: "invalid_code" });
      expect(s.calls).toHaveLength(1);
      expect(s.csrf()).toBe("initial");
    });
  }
});

describe("password confirmation", () => {
  const required = () =>
    json({ error: { code: "password_confirmation_required", message: "Confirm your password." } }, 403);

  test("confirms and retries once with the current CSRF token", async () => {
    const seen: AuthError[] = [];
    const s = setup([required(), json({ ok: true, linked: "" })], {
      onPasswordConfirmationRequired: async (error) => {
        seen.push(error);
        return true;
      },
    });
    expect(await s.client.disconnectSocial()).toEqual({ ok: true, linked: "" });
    expect(seen).toHaveLength(1);
    expect(seen[0]?.code).toBe("password_confirmation_required");
    expect(s.calls).toHaveLength(2);
    expect(s.calls[1]).toEqual(s.calls[0]!);
  });

  test("does not retry a second time", async () => {
    let prompts = 0;
    const s = setup([required(), required()], {
      onPasswordConfirmationRequired: () => {
        prompts++;
        return true;
      },
    });
    await expect(s.client.disableTwoFactor()).rejects.toMatchObject({
      status: 403,
      code: "password_confirmation_required",
    });
    expect(prompts).toBe(1);
    expect(s.calls).toHaveLength(2);
  });

  test("throws the original error when confirmation is cancelled or unavailable", async () => {
    const cancelled = setup([required()], { onPasswordConfirmationRequired: () => false });
    await expect(cancelled.client.connectSocial("google")).rejects.toMatchObject({
      code: "password_confirmation_required",
    });
    expect(cancelled.calls).toHaveLength(1);

    const unavailable = setup([required()]);
    await expect(unavailable.client.disableTwoFactor()).rejects.toMatchObject({
      code: "password_confirmation_required",
    });
    expect(unavailable.calls).toHaveLength(1);
  });

  test("does not prompt for /auth/ endpoints", async () => {
    let prompts = 0;
    const s = setup([required()], {
      onPasswordConfirmationRequired: () => {
        prompts++;
        return true;
      },
    });
    await expect(s.client.confirmPassword({ password: "pw" })).rejects.toBeInstanceOf(AuthError);
    expect(prompts).toBe(0);
    expect(s.calls).toHaveLength(1);
  });

  test("shares one prompt between concurrent requests", async () => {
    let prompts = 0;
    let count = 0;
    const client = createAuthClient({
      base: "",
      getCsrf: () => "token",
      setCsrf: () => {},
      fetch: async () => {
        count++;
        return count <= 2 ? required() : json({ ok: true, csrf: "token" });
      },
      onPasswordConfirmationRequired: async () => {
        prompts++;
        return true;
      },
    });
    await Promise.all([client.disableTwoFactor(), client.disableTwoFactor()]);
    expect(prompts).toBe(1);
    expect(count).toBe(4);
  });

  test("does not retry after the session changed during confirmation", async () => {
    let token = "first";
    let count = 0;
    const client = createAuthClient({
      base: "",
      getCsrf: () => token,
      setCsrf: (value) => {
        token = value;
      },
      fetch: async () => {
        count++;
        return required();
      },
      onPasswordConfirmationRequired: () => {
        token = "second";
        return true;
      },
    });
    await expect(client.disableTwoFactor()).rejects.toMatchObject({
      code: "password_confirmation_required",
    });
    expect(count).toBe(1);
  });
});

describe("errors", () => {
  async function failure(promise: Promise<unknown>): Promise<AuthError> {
    try {
      await promise;
    } catch (error) {
      expect(error).toBeInstanceOf(AuthError);
      return error as AuthError;
    }
    throw new Error("Expected the request to fail");
  }

  test("normalizes field errors", async () => {
    const s = setup([
      json({ error: { code: "validation", message: "Check the highlighted fields.", fields: { email: "Invalid" } } }, 422),
    ]);
    const error = await failure(s.client.changeEmail({ currentPassword: "pw", email: "x" }));
    expect(error).toMatchObject({
      name: "AuthError",
      status: 422,
      code: "validation",
      message: "Check the highlighted fields.",
      fields: { email: "Invalid" },
    });
  });

  test("normalizes non-JSON errors, network failures and invalid success responses", async () => {
    const s = setup([
      new Response("<html>Bad gateway</html>", { status: 502, statusText: "Bad Gateway" }),
      new TypeError("Failed to fetch"),
      new Response("not json", { status: 200 }),
    ]);
    const gateway = await failure(s.client.me());
    expect(gateway).toMatchObject({ status: 502, code: "error", message: "Bad Gateway" });
    expect(gateway.fields).toBeUndefined();
    expect(await failure(s.client.me())).toMatchObject({
      status: 0,
      code: "network_error",
      message: "Failed to fetch",
    });
    expect(await failure(s.client.me())).toMatchObject({ status: 200, code: "invalid_response" });
  });

  test("reports unauthenticated profile requests but not failed sign-in", async () => {
    const seen: string[] = [];
    const s = setup(
      [
        json({ error: { code: "unauthenticated", message: "Sign in to continue." } }, 401),
        json({ error: { code: "invalid_credentials", message: "Invalid credentials." } }, 401),
      ],
      { onUnauthenticated: (error) => void seen.push(error.code) },
    );
    await failure(s.client.socialStatus());
    await failure(s.client.login({ username: "ann", password: "bad" }));
    expect(seen).toEqual(["unauthenticated"]);
  });
});

test("client has no runtime dependencies or panel imports", () => {
  const source = readFileSync(new URL("./client.ts", import.meta.url), "utf8");
  expect(source).not.toMatch(/^\s*(import|export .* from)\b/m);
});

describe("X-Adminity-Tenant header", () => {
  const requiredCalls: Array<[string, (c: AuthClient) => Promise<unknown>]> = [
    ["confirmPassword", (c) => c.confirmPassword({ password: "pw" })],
    ["changePassword", (c) => c.changePassword({ currentPassword: "pw", newPassword: "new" })],
    ["changeEmail", (c) => c.changeEmail({ currentPassword: "pw", email: "ann@example.com" })],
    ["enableTwoFactor", (c) => c.enableTwoFactor()],
    ["confirmTwoFactor", (c) => c.confirmTwoFactor({ code: "123456" })],
    ["disableTwoFactor", (c) => c.disableTwoFactor()],
    ["regenerateRecoveryCodes", (c) => c.regenerateRecoveryCodes()],
    ["connectSocial", (c) => c.connectSocial("google")],
    ["disconnectSocial", (c) => c.disconnectSocial()],
  ];

  const exemptCalls: Array<[string, (c: AuthClient) => Promise<unknown>]> = [
    ["login", (c) => c.login({ username: "ann", password: "pw" })],
    ["logout", (c) => c.logout()],
    ["twoFactorChallenge", (c) => c.twoFactorChallenge({ code: "123456" })],
    ["forgotPassword", (c) => c.forgotPassword({ email: "ann@example.com" })],
    ["resetPassword", (c) => c.resetPassword({ token: "tok", email: "ann@example.com", password: "new" })],
    ["options (GET)", (c) => c.options()],
    ["me (GET)", (c) => c.me()],
    ["socialStatus (GET)", (c) => c.socialStatus()],
  ];

  test.each(requiredCalls)("sends X-Adminity-Tenant on %s", async (_name, call) => {
    const seen: Array<string | null> = [];
    const client = createAuthClient({
      base: "/admin",
      getCsrf: () => "tok",
      setCsrf: () => {},
      tenant: "org-a",
      fetch: async (_url, init) => {
        seen.push(new Headers(init?.headers).get("X-Adminity-Tenant"));
        return json({ ok: true, csrf: "tok" });
      },
    });
    await call(client);
    expect(seen).toEqual(["org-a"]);
  });

  test.each(exemptCalls)("omits X-Adminity-Tenant on exempt/GET %s", async (_name, call) => {
    const seen: Array<string | null> = [];
    const client = createAuthClient({
      base: "/admin",
      getCsrf: () => "tok",
      setCsrf: () => {},
      tenant: "org-a",
      fetch: async (_url, init) => {
        seen.push(new Headers(init?.headers).get("X-Adminity-Tenant"));
        return json({ ok: true, csrf: "tok" });
      },
    });
    await call(client);
    expect(seen).toEqual([null]);
  });

  test.each(requiredCalls)("reads the tenant getter on %s", async (_name, call) => {
    let active: string | null | undefined = "org-a";
    const seen: Array<string | null> = [];
    const { client } = createConfirmableAuthClient({
      base: "/admin",
      getCsrf: () => "tok",
      setCsrf: () => {},
      tenant: () => active,
      fetch: async (_url, init) => {
        seen.push(new Headers(init?.headers).get("X-Adminity-Tenant"));
        return json({ ok: true, csrf: "tok" });
      },
    });
    for (const value of ["org-a", "org-b", null, undefined, ""]) {
      active = value;
      await call(client);
    }
    expect(seen).toEqual(["org-a", "org-b", null, null, null]);
  });

  test("omits the header for every call when tenant is not configured", async () => {
    const seen: Array<boolean> = [];
    const client = createAuthClient({
      base: "/admin",
      getCsrf: () => "tok",
      setCsrf: () => {},
      fetch: async (_url, init) => {
        seen.push(new Headers(init?.headers).has("X-Adminity-Tenant"));
        return json({ ok: true, csrf: "tok" });
      },
    });
    for (const [, call] of [...requiredCalls, ...exemptCalls]) await call(client);
    expect(seen).toEqual([...requiredCalls, ...exemptCalls].map(() => false));
  });

  test.each(exemptCalls)("omits dynamic tenant on exempt/GET %s", async (_name, call) => {
    const seen: Array<boolean> = [];
    const client = createAuthClient({
      base: "/admin",
      getCsrf: () => "tok",
      setCsrf: () => {},
      tenant: () => "org-a",
      fetch: async (_url, init) => {
        seen.push(new Headers(init?.headers).has("X-Adminity-Tenant"));
        return json({ ok: true, csrf: "tok" });
      },
    });
    await call(client);
    expect(seen).toEqual([false]);
  });

  test("lets a custom fetch inject the tenant header", async () => {
    const received: Array<string | null> = [];
    const client = createAuthClient({
      base: "",
      getCsrf: () => "tok",
      setCsrf: () => {},
      fetch: async (_url, init) => {
        const headers = new Headers(init?.headers);
        headers.set("X-Adminity-Tenant", "host-tenant");
        received.push(headers.get("X-Adminity-Tenant"));
        return json({ confirmed: true, expiresAt: "later" });
      },
    });
    expect(await client.confirmPassword({ password: "pw" })).toEqual({ confirmed: true, expiresAt: "later" });
    expect(received).toEqual(["host-tenant"]);
  });

  test("preserves tenant_changed errors without retrying", async () => {
    const message = "The organization changed in another tab. Reload the page.";
    let prompts = 0;
    const s = setup([json({ error: { code: "tenant_changed", message } }, 409)], {
      tenant: "org-a",
      onPasswordConfirmationRequired: () => {
        prompts++;
        return true;
      },
    });
    await expect(s.client.changePassword({ currentPassword: "pw", newPassword: "new" })).rejects.toMatchObject({
      name: "AuthError",
      status: 409,
      code: "tenant_changed",
      message,
    });
    expect(s.calls).toHaveLength(1);
    expect(prompts).toBe(0);
  });

  test("supports dynamic tenant getter and omits header when undefined", async () => {
    let active: string | undefined = "org-a";
    const seen: Array<string | null> = [];
    const client = createAuthClient({
      base: "/admin",
      getCsrf: () => "tok",
      setCsrf: () => {},
      tenant: () => active,
      fetch: async (_url, init) => {
        seen.push(new Headers(init?.headers).get("X-Adminity-Tenant"));
        return json({ ok: true, csrf: "tok" });
      },
    });
    await client.confirmPassword({ password: "pw" });
    active = "org-b";
    await client.changePassword({ currentPassword: "pw", newPassword: "new" });
    active = undefined;
    await client.disableTwoFactor();
    expect(seen).toEqual(["org-a", "org-b", null]);
  });
});
