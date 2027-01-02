import { beforeEach, describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { AuthError } from "./client";
import {
  createConfirmableAuthClient,
  createForgotPasswordController,
  createLoginController,
  createPasswordConfirmationController,
  createResetPasswordController,
  createSecuritySettingsController,
  createSocialAccountsController,
  createTwoFactorChallengeController,
  socialErrorTranslationKey,
  type ControllerStatus,
} from "./headless";

type Call = { method: string; path: string; body: unknown; csrf: string | null };
type Reply = Response | Record<string, unknown> | Promise<Response>;

const json = (status: number, data: unknown) =>
  new Response(JSON.stringify(data), { status, headers: { "Content-Type": "application/json" } });
const fail = (status: number, code: string, message: string, fields?: Record<string, string>) =>
  json(status, { error: { code, message, fields } });
const session = {
  user: { id: "1", username: "ann", name: "Ann", role: "user" },
  csrf: "session-csrf",
};
const providers = [
  { name: "google", label: "Google" },
  { name: "github", label: "GitHub" },
];

let calls: Call[];
let handlers: Record<string, (call: Call) => Reply>;
let csrf: string;
let auth: ReturnType<typeof createConfirmableAuthClient>;

const posts = (path: string) => calls.filter((c) => c.method === "POST" && c.path === path);

async function until(check: () => boolean) {
  for (let i = 0; i < 100; i++) {
    if (check()) return;
    await new Promise((resolve) => setTimeout(resolve, 0));
  }
  throw new Error("Condition was not reached.");
}

beforeEach(() => {
  calls = [];
  handlers = {};
  csrf = "initial-csrf";
  auth = createConfirmableAuthClient({
    base: "/admin",
    getCsrf: () => csrf,
    setCsrf: (token) => {
      csrf = token;
    },
    fetch: async (url, init = {}) => {
      const call: Call = {
        method: init.method ?? "GET",
        path: url.slice("/admin/api".length),
        body: typeof init.body === "string" ? JSON.parse(init.body) : undefined,
        csrf: new Headers(init.headers).get("X-CSRF-Token"),
      };
      calls.push(call);
      const handler = handlers[call.method + " " + call.path];
      if (handler) {
        const reply = await handler(call);
        return reply instanceof Response ? reply : json(200, reply);
      }
      switch (call.method + " " + call.path) {
        case "GET /auth/options":
          return json(200, {
            dev: false,
            password: ["local"],
            remember: true,
            passwordReset: true,
            social: [providers[0]],
          });
        case "POST /auth/login":
        case "POST /auth/two-factor-challenge":
          return json(200, session);
        case "GET /profile/social":
          return json(200, { linked: "", label: "", providers });
        case "POST /profile/two-factor/enable":
          return json(200, { secret: "SECRET123", qrSvg: "<svg></svg>", otpauthUrl: "otpauth://totp/ann" });
        case "POST /profile/two-factor/confirm":
          return json(200, { ok: true, recoveryCodes: ["code-one", "code-two"] });
        case "POST /profile/two-factor/recovery-codes":
          return json(200, { recoveryCodes: ["new-one"] });
        default:
          return json(200, { ok: true });
      }
    },
  });
});

describe("login", () => {
  test("signs in with remember me and waits for the host", async () => {
    let hostLoaded = false;
    const login = createLoginController(auth.client, {
      onAuthenticated: async (s) => {
        expect(s.user.username).toBe("ann");
        expect(login.getState().status).toBe("submitting");
        hostLoaded = true;
      },
    });
    await login.loadOptions();
    expect(login.getState().options.social).toEqual([providers[0]]);
    const statuses: ControllerStatus[] = [];
    const unsubscribe = login.subscribe((s) => {
      if (statuses[statuses.length - 1] !== s.status) statuses.push(s.status);
    });
    const initial = login.getState();
    expect(await login.login({ username: "ann", password: "secret", remember: true })).toBe(true);
    expect(posts("/auth/login")[0]?.body).toEqual({ username: "ann", password: "secret", remember: true });
    expect(hostLoaded).toBe(true);
    expect(login.getState()).toMatchObject({ status: "success", session });
    expect(statuses).toEqual(["idle", "submitting", "success"]);
    expect(initial.status).toBe("idle");
    expect(JSON.stringify(login.getState())).not.toContain('"secret"');
    unsubscribe();
    const count = statuses.length;
    login.setView("forgot");
    expect(statuses).toHaveLength(count);
    expect(login.socialLoginUrl("google")).toBe("/admin/api/auth/social/google/redirect");
  });

  test("reports a rejected sign-in and field errors, then allows another attempt", async () => {
    const login = createLoginController(auth.client);
    handlers["POST /auth/login"] = () =>
      fail(422, "validation", "Invalid login.", { username: "Unknown user." });
    expect(await login.login({ username: "ann", password: "bad" })).toBe(false);
    expect(posts("/auth/login")[0]?.body).toEqual({ username: "ann", password: "bad", remember: false });
    expect(login.getState()).toMatchObject({
      status: "error",
      error: { code: "validation", message: "Invalid login.", status: 422 },
      fields: { username: "Unknown user." },
      session: null,
    });
    delete handlers["POST /auth/login"];
    expect(await login.login({ username: "ann", password: "secret" })).toBe(true);
    expect(login.getState()).toMatchObject({ status: "success", error: null, fields: {} });
  });

  test("loads disabled features, keeps defaults on failure, and retains social callback errors", async () => {
    handlers["GET /auth/options"] = () => ({
      dev: false,
      password: [],
      remember: false,
      passwordReset: false,
      social: [],
    });
    const login = createLoginController(auth.client, {
      route: { path: "/login", search: "?socialError=social_denied" },
    });
    await login.loadOptions();
    expect(login.getState().options).toEqual({
      dev: false,
      passwordEnabled: false,
      supportsRemember: false,
      supportsReset: false,
      social: [],
    });
    expect(login.getState().socialError).toBe("social_denied");

    handlers["GET /auth/options"] = () => fail(500, "error", "Unavailable");
    const fallback = createLoginController(auth.client);
    const defaults = fallback.getState().options;
    await fallback.loadOptions();
    expect(fallback.getState()).toMatchObject({ status: "idle", options: defaults });

    await login.login({ username: "ann", password: "secret" });
    expect(login.getState().socialError).toBe("");
  });

  test("reports a failure while the host loads the authenticated session", async () => {
    const login = createLoginController(
      {
        options: async () => ({ dev: false, password: ["local"], redirect: false, remember: true, twoFactor: false, passwordReset: true, social: [] }),
        login: async () => session,
        twoFactorChallenge: async () => session,
        forgotPassword: async () => ({ ok: true as const, message: "" }),
        resetPassword: async () => ({ ok: true as const }),
        socialLoginUrl: (provider) => provider,
      },
      {
        onAuthenticated: () => {
          throw new AuthError(500, "meta_failed", "Could not load the panel.");
        },
      },
    );
    expect(await login.login({ email: "ann@example.com", password: "secret" })).toBe(false);
    expect(login.getState()).toMatchObject({ status: "error", error: { code: "meta_failed" } });
  });
});

describe("two-factor challenge", () => {
  test("transitions from login, retains the challenge after an invalid code, and completes", async () => {
    handlers["POST /auth/login"] = () => json(202, { twoFactorRequired: true });
    let attempts = 0;
    handlers["POST /auth/two-factor-challenge"] = () =>
      ++attempts === 1
        ? fail(422, "invalid_code", "The verification code is invalid.", { code: "Invalid code." })
        : session;
    let authenticated = 0;
    const login = createLoginController(auth.client, { onAuthenticated: () => void authenticated++ });
    expect(await login.login({ username: "ann", password: "secret" })).toBe(false);
    expect(login.getState()).toMatchObject({ view: "two-factor", status: "idle", useRecovery: false, session: null });
    expect(authenticated).toBe(0);

    expect(await login.verifyTwoFactor(" 000000 ")).toBe(false);
    expect(login.getState()).toMatchObject({
      view: "two-factor",
      status: "error",
      error: { message: "The verification code is invalid." },
      fields: { code: "Invalid code." },
    });
    expect(await login.verifyTwoFactor(" 123456 ")).toBe(true);
    expect(posts("/auth/two-factor-challenge").map((c) => c.body)).toEqual([
      { code: "000000" },
      { code: "123456" },
    ]);
    expect(login.getState()).toMatchObject({ status: "success", session, error: null });
    expect(authenticated).toBe(1);
  });

  test("accepts a recovery code from the challenge route", async () => {
    const login = createLoginController(auth.client, { route: { path: "/two-factor-challenge" } });
    expect(login.getState().view).toBe("two-factor");
    login.setUseRecovery(true);
    expect(await login.verifyTwoFactor(" recovery-1 ")).toBe(true);

    const challenge = createTwoFactorChallengeController(auth.client);
    challenge.setUseRecovery(true);
    expect(await challenge.verify(" recovery-2 ")).toBe(true);
    expect(await challenge.verify({ code: " 654321 " })).toBe(true);
    expect(posts("/auth/two-factor-challenge").map((c) => c.body)).toEqual([
      { recoveryCode: "recovery-1" },
      { recoveryCode: "recovery-2" },
      { code: "654321" },
    ]);
    expect(challenge.getState()).toMatchObject({ status: "success", session });
  });
});

describe("password reset", () => {
  test("requests a reset link with a trimmed email", async () => {
    const forgot = createForgotPasswordController(auth.client);
    expect(await forgot.submit({ email: " ann@example.com " })).toBe(true);
    expect(posts("/auth/forgot-password")[0]?.body).toEqual({ email: "ann@example.com" });
    expect(forgot.getState().status).toBe("success");

    const login = createLoginController(auth.client);
    login.setView("forgot");
    expect(await login.forgotPassword({ email: " ann@example.com " })).toBe(true);
    expect(login.getState()).toMatchObject({ view: "forgot", status: "success", notice: "resetLinkSent" });

    handlers["POST /auth/forgot-password"] = () =>
      fail(422, "validation", "Invalid email.", { email: "Invalid email." });
    expect(await forgot.submit({ email: "bad" })).toBe(false);
    expect(forgot.getState()).toMatchObject({ status: "error", fields: { email: "Invalid email." } });
    forgot.reset();
    expect(forgot.getState().status).toBe("idle");
  });

  test("resets the password from the emailed link and rejects mismatched passwords", async () => {
    let done = 0;
    const route = { path: "/reset-password/a%2Fb", search: "?email=ann%40example.com" };
    const reset = createResetPasswordController(auth.client, { route, onSuccess: () => void done++ });
    expect(reset.getState()).toMatchObject({ token: "a/b", email: "ann@example.com" });
    expect(await reset.submit({ password: "new-password", confirmPassword: "different" })).toBe(false);
    expect(reset.getState()).toMatchObject({
      status: "error",
      error: { code: "passwords_mismatch" },
      fields: { confirmPassword: "Passwords do not match." },
    });
    expect(posts("/auth/reset-password")).toHaveLength(0);

    expect(await reset.submit({ password: "new-password", confirmPassword: "new-password" })).toBe(true);
    expect(posts("/auth/reset-password")[0]?.body).toEqual({
      token: "a/b",
      email: "ann@example.com",
      password: "new-password",
    });
    expect(done).toBe(1);

    const login = createLoginController(auth.client);
    login.syncRoute(route);
    expect(login.getState().view).toBe("reset");
    expect(
      await login.resetPassword({
        email: " ann@example.com ",
        password: "new-password",
        confirmPassword: "new-password",
      }),
    ).toBe(true);
    expect(login.getState()).toMatchObject({ view: "login", status: "success", notice: "passwordResetDone" });
  });

  test("keeps the reset view when the token is rejected", async () => {
    handlers["POST /auth/reset-password"] = () => fail(422, "invalid_token", "The reset link is invalid.");
    const route = { path: "/reset-password/expired", search: "?email=ann@example.com" };
    const login = createLoginController(auth.client, { route });
    expect(await login.resetPassword({ password: "new", confirmPassword: "new" })).toBe(false);
    expect(login.getState()).toMatchObject({
      view: "reset",
      status: "error",
      error: { message: "The reset link is invalid." },
      notice: null,
    });
    const reset = createResetPasswordController(auth.client, { route });
    expect(await reset.submit({ password: "new", confirmPassword: "new" })).toBe(false);
    expect(reset.getState()).toMatchObject({ token: "expired", status: "error" });
  });
});

describe("security settings", () => {
  test("changes the password and uses the rotated CSRF token", async () => {
    handlers["POST /profile/password"] = () => ({ ok: true, csrf: "rotated-csrf" });
    const security = createSecuritySettingsController(auth.client);
    expect(
      await security.changePassword({
        currentPassword: "old-password",
        newPassword: "new-password",
        confirmPassword: "mismatch",
      }),
    ).toBe(false);
    expect(security.getState()).toMatchObject({ status: "error", error: { code: "passwords_mismatch" } });
    expect(posts("/profile/password")).toHaveLength(0);

    expect(
      await security.changePassword({
        currentPassword: "old-password",
        newPassword: "new-password",
        confirmPassword: "new-password",
      }),
    ).toBe(true);
    expect(posts("/profile/password")[0]).toMatchObject({
      body: { currentPassword: "old-password", newPassword: "new-password" },
      csrf: "initial-csrf",
    });
    expect(security.getState().sections.password.status).toBe("success");
    expect(JSON.stringify(security.getState())).not.toContain("new-password");
    await security.enableTwoFactor();
    expect(posts("/profile/two-factor/enable")[0]?.csrf).toBe("rotated-csrf");
  });

  test("reports a rejected password change in its own section", async () => {
    handlers["POST /profile/password"] = () =>
      fail(403, "invalid_password", "Current password is incorrect.", {
        currentPassword: "Current password is incorrect.",
      });
    const security = createSecuritySettingsController(auth.client);
    expect(
      await security.changePassword({ currentPassword: "wrong", newPassword: "new", confirmPassword: "new" }),
    ).toBe(false);
    expect(security.getState().sections.password).toMatchObject({
      status: "error",
      error: { message: "Current password is incorrect." },
      fields: { currentPassword: "Current password is incorrect." },
    });
    expect(security.getState().sections.email.status).toBe("idle");
  });

  test("changes the email and notifies the host", async () => {
    const changed: string[] = [];
    const security = createSecuritySettingsController(auth.client, {
      email: "ann@example.com",
      onEmailChanged: (email) => void changed.push(email),
    });
    expect(await security.changeEmail({ currentPassword: "current", email: " new@example.com " })).toBe(true);
    expect(posts("/profile/email")[0]?.body).toEqual({ currentPassword: "current", email: "new@example.com" });
    expect(security.getState()).toMatchObject({ status: "success", email: "new@example.com" });
    expect(changed).toEqual(["new@example.com"]);

    handlers["POST /profile/email"] = () => fail(422, "validation", "Email is taken.", { email: "Email is taken." });
    expect(await security.changeEmail({ currentPassword: "current", email: "taken@example.com" })).toBe(false);
    expect(security.getState()).toMatchObject({
      status: "error",
      email: "new@example.com",
      fields: { email: "Email is taken." },
    });
    expect(changed).toHaveLength(1);
  });

  test("sets up, confirms, regenerates recovery codes and disables two-factor authentication", async () => {
    const security = createSecuritySettingsController(auth.client);
    expect(await security.enableTwoFactor()).toBe(true);
    expect(security.getState().setup).toEqual({
      secret: "SECRET123",
      qrSvg: "<svg></svg>",
      otpauthUrl: "otpauth://totp/ann",
    });

    handlers["POST /profile/two-factor/confirm"] = () =>
      fail(422, "invalid_code", "The verification code is invalid.");
    expect(await security.confirmTwoFactor({ code: " 111111 " })).toBe(false);
    expect(security.getState()).toMatchObject({
      status: "error",
      twoFactorEnabled: false,
      setup: { secret: "SECRET123" },
      error: { message: "The verification code is invalid." },
    });

    delete handlers["POST /profile/two-factor/confirm"];
    expect(await security.confirmTwoFactor({ code: " 123456 " })).toBe(true);
    expect(posts("/profile/two-factor/confirm").map((c) => c.body)).toEqual([
      { code: "111111" },
      { code: "123456" },
    ]);
    expect(security.getState()).toMatchObject({
      status: "success",
      twoFactorEnabled: true,
      setup: null,
      recoveryCodes: ["code-one", "code-two"],
    });

    expect(await security.regenerateRecoveryCodes()).toBe(true);
    expect(security.getState().recoveryCodes).toEqual(["new-one"]);

    expect(await security.disableTwoFactor()).toBe(true);
    expect(security.getState()).toMatchObject({
      status: "success",
      twoFactorEnabled: false,
      setup: null,
      recoveryCodes: [],
    });
  });

  test("handles an enable response when two-factor authentication is already enabled", async () => {
    handlers["POST /profile/two-factor/enable"] = () => ({ enabled: true });
    const security = createSecuritySettingsController(auth.client);
    security.initialize({ email: "ann@example.com" });
    expect(await security.enableTwoFactor()).toBe(true);
    expect(security.getState()).toMatchObject({ email: "ann@example.com", twoFactorEnabled: true, setup: null });
  });
});

describe("social accounts", () => {
  test("loads status and returns the URL for connecting a provider", async () => {
    handlers["POST /profile/social/github/connect"] = () => ({ url: "https://github.example/authorize" });
    const social = createSocialAccountsController(auth.client);
    expect(await social.load()).toBe(true);
    expect(social.getState().availableProviders).toEqual(providers);
    expect(await social.connect("github")).toBe("https://github.example/authorize");
    expect(posts("/profile/social/github/connect")[0]?.csrf).toBe("initial-csrf");
    expect(social.getState()).toMatchObject({
      status: "success",
      redirectUrl: "https://github.example/authorize",
      connectingProvider: null,
    });
  });

  test("reports connection and loading errors", async () => {
    handlers["POST /profile/social/google/connect"] = () => fail(403, "social_impersonation", "Forbidden");
    const social = createSocialAccountsController(auth.client);
    expect(await social.connect("google")).toBeNull();
    expect(social.getState()).toMatchObject({
      status: "error",
      error: { code: "social_impersonation" },
      redirectUrl: null,
    });
    expect(socialErrorTranslationKey(social.getState().error!)).toBe("socialErrImpersonation");

    handlers["GET /profile/social"] = () => fail(500, "error", "Could not load accounts.");
    expect(await social.load()).toBe(false);
    expect(social.getState()).toMatchObject({
      status: "error",
      account: null,
      error: { message: "Could not load accounts." },
    });
    expect(socialErrorTranslationKey(social.getState().error!)).toBeNull();
  });

  test("disconnects the linked account and notifies the host", async () => {
    handlers["GET /profile/social"] = () => ({ linked: "github", label: "GitHub", providers });
    const changes: string[] = [];
    let refreshed = false;
    const social = createSocialAccountsController(auth.client, {
      search: "?socialLinked=1",
      onChange: (provider) => void changes.push(provider),
      onDisconnected: () => {
        refreshed = true;
        throw new Error("Refresh failed.");
      },
    });
    expect(social.getState().notice).toBe("socialLinkSuccess");
    await social.load();
    expect(social.getState()).toMatchObject({ notice: "socialLinkSuccess", availableProviders: [] });
    expect(await social.disconnect()).toBe(true);
    expect(changes).toEqual(["local"]);
    expect(refreshed).toBe(true);
    expect(posts("/profile/social/disconnect")).toHaveLength(1);
    expect(social.getState()).toMatchObject({
      status: "success",
      notice: "socialUnlinkSuccess",
      account: { linked: "", label: "" },
      availableProviders: providers,
    });
  });

  test("retains the callback error after loading social accounts", async () => {
    const social = createSocialAccountsController(auth.client, { search: "?socialError=social_email_taken" });
    await social.load();
    expect(social.getState()).toMatchObject({ status: "error", error: { code: "social_email_taken" } });
    expect(socialErrorTranslationKey(social.getState().error!)).toBe("socialErrEmailTaken");
  });
});

describe("password confirmation", () => {
  test("keeps the dialog open after wrong credentials and retries the original request once", async () => {
    let confirmed = false;
    handlers["POST /auth/confirm"] = (call) => {
      confirmed = (call.body as { password: string }).password === "correct";
      return confirmed
        ? { confirmed: true, expiresAt: "" }
        : fail(401, "invalid_credentials", "Invalid password.");
    };
    handlers["POST /profile/two-factor/disable"] = () =>
      confirmed ? { ok: true } : fail(403, "password_confirmation_required", "Confirm your password");

    const security = createSecuritySettingsController(auth.client, { twoFactorEnabled: true });
    const c = auth.confirmation;
    const pending = security.disableTwoFactor();
    await until(() => c.getState().open);
    expect(security.getState().status).toBe("submitting");

    expect(await c.submit({ password: "" })).toBe(false);
    expect(posts("/auth/confirm")).toHaveLength(0);
    expect(await c.submit({ password: "wrong" })).toBe(false);
    expect(c.getState()).toMatchObject({
      open: true,
      status: "error",
      errorTranslationKey: "confirmPasswordInvalid",
    });
    expect(await c.submit({ password: "correct" })).toBe(true);
    expect(await pending).toBe(true);
    expect(c.getState()).toMatchObject({ open: false, status: "success", error: null });
    expect(security.getState().twoFactorEnabled).toBe(false);
    expect(calls.filter((x) => x.method === "POST").map((x) => x.path)).toEqual([
      "/profile/two-factor/disable",
      "/auth/confirm",
      "/auth/confirm",
      "/profile/two-factor/disable",
    ]);
  });

  test("keeps the social account linked when confirmation is cancelled", async () => {
    handlers["GET /profile/social"] = () => ({ linked: "github", label: "GitHub", providers });
    handlers["POST /profile/social/disconnect"] = () =>
      fail(403, "password_confirmation_required", "Confirm your password");
    const changes: string[] = [];
    const social = createSocialAccountsController(auth.client, {
      onChange: (provider) => void changes.push(provider),
    });
    await social.load();
    const pending = social.disconnect();
    await until(() => auth.confirmation.getState().open);
    auth.confirmation.cancel();
    expect(await pending).toBe(false);
    expect(posts("/profile/social/disconnect")).toHaveLength(1);
    expect(changes).toEqual([]);
    expect(auth.confirmation.getState()).toMatchObject({ open: false, status: "idle" });
    expect(social.getState()).toMatchObject({
      status: "error",
      error: { code: "password_confirmation_required" },
      account: { linked: "github" },
    });
  });

  test("retries only once", async () => {
    handlers["POST /profile/two-factor/disable"] = () =>
      fail(403, "password_confirmation_required", "Confirm your password");
    const security = createSecuritySettingsController(auth.client, { twoFactorEnabled: true });
    const pending = security.disableTwoFactor();
    await until(() => auth.confirmation.getState().open);
    await auth.confirmation.submit({ password: "correct" });
    expect(await pending).toBe(false);
    expect(posts("/profile/two-factor/disable")).toHaveLength(2);
    expect(auth.confirmation.getState().open).toBe(false);
    expect(security.getState()).toMatchObject({ status: "error", twoFactorEnabled: true });
  });

  test("reports rate limits and ignores a response received after closing", async () => {
    let resolve!: (value: { confirmed: true; expiresAt: string }) => void;
    let limited = true;
    const c = createPasswordConfirmationController({
      confirmPassword: () =>
        limited
          ? Promise.reject(new AuthError(429, "rate_limited", "Too many attempts."))
          : new Promise((r) => {
              resolve = r;
            }),
    });
    const first = c.prompt();
    expect(c.prompt()).toBe(first);
    expect(await c.submit({ password: "pw" })).toBe(false);
    expect(c.getState().errorTranslationKey).toBe("confirmPasswordLimited");

    limited = false;
    const submitting = c.submit({ password: "pw" });
    expect(await c.submit({ password: "pw" })).toBe(false);
    c.dispose();
    expect(await first).toBe(false);
    const second = c.prompt();
    resolve({ confirmed: true, expiresAt: "" });
    expect(await submitting).toBe(false);
    expect(c.getState().open).toBe(true);
    c.cancel();
    expect(await second).toBe(false);
  });

  test("supports a standalone confirmation and a manual retry hook", async () => {
    const c = createPasswordConfirmationController(auth.client);
    let attempts = 0;
    const result = c.withConfirmation(async () => {
      if (++attempts === 1) throw new AuthError(403, "password_confirmation_required", "Confirm your password");
      return "done";
    });
    await until(() => c.getState().open);
    await c.submit({ password: "correct" });
    expect(await result).toBe("done");
    expect(attempts).toBe(2);

    expect(await c.submit({ password: "correct" })).toBe(true);
    expect(c.getState()).toMatchObject({ open: false, status: "success" });

    await expect(
      c.withConfirmation(async () => {
        throw new AuthError(500, "error", "Failed");
      }),
    ).rejects.toThrow("Failed");
    expect(c.getState().open).toBe(false);
  });
});

test("headless controllers depend only on the authentication client", () => {
  const source = readFileSync(new URL("./headless.ts", import.meta.url), "utf8");
  const imports = [...source.matchAll(/\bfrom\s+["']([^"']+)["']/g)].map((m) => m[1]);
  expect(imports).toEqual(["./client"]);
  expect(source).not.toMatch(/\b(?:window|document|localStorage)\b/);
});

describe("createConfirmableAuthClient tenant header", () => {
  test("threads tenant getter to confirmPassword and retried protected call", async () => {
    let activeTenant = "org-a";
    const calls: Array<{ url: string; tenant: string | null }> = [];
    let attempt = 0;
    const { client, confirmation } = createConfirmableAuthClient({
      base: "/admin",
      getCsrf: () => "tok",
      setCsrf: () => {},
      tenant: () => activeTenant,
      fetch: async (url, init) => {
        calls.push({ url, tenant: new Headers(init?.headers).get("X-Adminity-Tenant") });
        if (url.endsWith("/profile/two-factor/disable") && attempt++ === 0) {
          return new Response(
            JSON.stringify({ error: { code: "password_confirmation_required", message: "Confirm password" } }),
            { status: 403, headers: { "Content-Type": "application/json" } },
          );
        }
        return new Response(JSON.stringify({ ok: true, csrf: "tok" }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      },
    });

    const pending = client.disableTwoFactor();
    await new Promise((r) => setTimeout(r, 0));
    expect(confirmation.getState().open).toBe(true);
    const ok = await confirmation.submit({ password: "secret" });
    expect(ok).toBe(true);
    await pending;
    expect(calls).toEqual([
      { url: "/admin/api/profile/two-factor/disable", tenant: "org-a" },
      { url: "/admin/api/auth/confirm", tenant: "org-a" },
      { url: "/admin/api/profile/two-factor/disable", tenant: "org-a" },
    ]);
  });
});
