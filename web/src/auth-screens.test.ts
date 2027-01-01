import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, fireEvent, cleanup, waitFor, screen, within } from "@testing-library/svelte";
import Login from "./components/Login.svelte";
import Profile from "./components/Profile.svelte";
import SocialAccounts from "./components/SocialAccounts.svelte";
import PasswordConfirmation from "./components/PasswordConfirmation.svelte";
import ProfileScreen from "./generated/ProfileScreen.svelte";
import { base, setCsrf } from "./lib/api";
import { navigate, router } from "./lib/router.svelte";
import { app, t } from "./lib/state.svelte";
import { socialError } from "./lib/social";

type Call = { method: string; path: string; body: unknown; csrf: string | null };
type Reply = Response | Record<string, unknown> | Promise<Response>;

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
const fail = (status: number, code: string, message: string) => json(status, { error: { code, message } });
const me = { user: { id: "1", username: "ann", name: "Ann", role: "user" }, csrf: "meta-csrf", impersonator: "", can: {} };

let calls: Call[];
let handlers: Record<string, (call: Call) => Reply>;
let twoFactorEnabled: boolean;
let canChange: boolean;
let linked: string;

const posted = () => calls.filter((c) => c.method === "POST");
const posts = (path: string) => calls.filter((c) => c.method === "POST" && c.path === path);

async function fill(label: string, value: string, container: HTMLElement = document.body) {
  await fireEvent.input(within(container).getByLabelText(label), { target: { value } });
}

async function click(name: string | RegExp, container: HTMLElement = document.body) {
  await fireEvent.click(await within(container).findByRole("button", { name }));
}

async function submit(label: string, container: HTMLElement = document.body) {
  const field = await within(container).findByLabelText(label);
  await fireEvent.submit(field.closest("form")!);
}

function route(path: string, search = "") {
  navigate("/");
  window.history.replaceState({}, "", base + path + search);
  router.path = path;
  router.search = search;
}

beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => {});
  calls = [];
  handlers = {};
  twoFactorEnabled = false;
  canChange = true;
  linked = "";
  app.locale = "en";
  app.me = null;
  app.toasts = [];
  setCsrf("initial-csrf");
  route("/login");
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit = {}) => {
    const full = String(url);
    const call: Call = {
      method: init.method ?? "GET",
      path: full.slice((base + "/api").length),
      body: init.body ? JSON.parse(String(init.body)) : undefined,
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
        return json(200, { dev: false, password: ["local"], remember: true, passwordReset: true, social: [{ name: "google", label: "Google" }] });
      case "GET /meta":
        return json(200, { brand: "Adminity", dev: false, resources: [], plugins: [], trash: {}, me });
      case "GET /profile":
        return json(200, {
          profile: { displayName: "Ann", email: "ann@example.com", locale: "en", timezone: "UTC" },
          role: "user", provider: linked || "local",
          canChangePassword: canChange, canChangeEmail: canChange, twoFactorEnabled,
        });
      case "GET /settings":
        return json(200, { definitions: [], values: {} });
      case "GET /profile/social":
        return json(200, { linked, label: linked ? "GitHub" : "", providers: [{ name: "google", label: "Google" }, { name: "github", label: "GitHub" }] });
      case "POST /profile/two-factor/enable":
        return json(200, { secret: "SECRET123", qrSvg: "<svg data-testid=\"qr\"></svg>" });
      case "POST /profile/two-factor/confirm":
        return json(200, { ok: true, recoveryCodes: ["code-one", "code-two"] });
      case "POST /profile/two-factor/recovery-codes":
        return json(200, { recoveryCodes: ["new-one"] });
      default:
        return json(200, { ok: true });
    }
  }));
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  setCsrf("");
});

describe("login", () => {
  it("signs in with remember me, loads the panel and navigates home", async () => {
    render(Login);
    await screen.findByRole("button", { name: "Sign in with Google" });
    await fill("Username", "ann");
    await fill("Password", "secret");
    await fireEvent.click(screen.getByRole("checkbox", { name: t("keepSignedIn") }));
    await click("Sign in");
    await waitFor(() => expect(router.path).toBe("/"));
    expect(posts("/auth/login")[0]?.body).toEqual({ username: "ann", password: "secret", remember: true });
    expect(app.me?.user.username).toBe("ann");
    expect(calls.some((c) => c.path === "/meta")).toBe(true);
  });

  it("shows a rejected sign-in and allows another attempt", async () => {
    handlers["POST /auth/login"] = () => fail(401, "invalid_credentials", "These credentials do not match.");
    render(Login);
    await fill(t("username"), "ann");
    await fill(t("password"), "bad");
    await submit(t("username"));
    expect((await screen.findByRole("alert")).textContent).toBe("These credentials do not match.");
    expect(router.path).toBe("/login");
    expect(app.me).toBeNull();
    expect((screen.getByRole("button", { name: t("signIn") }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("hides disabled features and shows social callback errors", async () => {
    route("/login", "?socialError=social_denied");
    handlers["GET /auth/options"] = () => ({ dev: false, password: ["local"], remember: false, passwordReset: false, social: [] });
    render(Login);
    expect((await screen.findByRole("alert")).textContent).toBe(socialError("social_denied"));
    await waitFor(() => expect(screen.queryByRole("checkbox")).toBeNull());
    expect(screen.queryByRole("button", { name: t("forgotPassword") })).toBeNull();
    expect(screen.queryByRole("button", { name: /Sign in with/ })).toBeNull();
  });
});

describe("two-factor challenge", () => {
  async function start() {
    handlers["POST /auth/login"] = () => json(202, { twoFactorRequired: true });
    render(Login);
    await fill(t("username"), "ann");
    await fill(t("password"), "secret");
    await submit(t("username"));
    await screen.findByLabelText(t("twoFactorCode"));
  }

  it("shows an invalid code and then completes with a trimmed code", async () => {
    let attempts = 0;
    handlers["POST /auth/two-factor-challenge"] = () =>
      ++attempts === 1 ? fail(422, "invalid_code", "The verification code is invalid.") : { ok: true };
    await start();
    expect(router.path).toBe("/login");
    expect(app.me).toBeNull();
    await fill(t("twoFactorCode"), " 000000 ");
    await submit(t("twoFactorCode"));
    expect((await screen.findByRole("alert")).textContent).toBe("The verification code is invalid.");
    await fill(t("twoFactorCode"), " 123456 ");
    await submit(t("twoFactorCode"));
    await waitFor(() => expect(router.path).toBe("/"));
    expect(posts("/auth/two-factor-challenge").map((c) => c.body)).toEqual([{ code: "000000" }, { code: "123456" }]);
    expect(app.me?.user.username).toBe("ann");
  });

  it("opens from the challenge route and accepts a recovery code", async () => {
    route("/two-factor-challenge");
    render(Login);
    await click(t("useRecoveryCode"));
    await fill(t("twoFactorRecoveryCode"), " recovery-1 ");
    await submit(t("twoFactorRecoveryCode"));
    await waitFor(() => expect(router.path).toBe("/"));
    expect(posts("/auth/two-factor-challenge")[0]?.body).toEqual({ recoveryCode: "recovery-1" });
  });
});

describe("password reset", () => {
  it("requests a reset link with a trimmed email", async () => {
    render(Login);
    await click(t("forgotPassword"));
    await fill(t("email"), " ann@example.com ");
    await click(t("sendResetLink"));
    expect((await screen.findByRole("status")).textContent).toBe(t("resetLinkSent"));
    expect(posts("/auth/forgot-password")[0]?.body).toEqual({ email: "ann@example.com" });
  });

  it("resets the password from the emailed link", async () => {
    route("/reset-password/a%2Fb", "?email=ann%40example.com");
    render(Login);
    await waitFor(() => expect((screen.getByLabelText(t("email")) as HTMLInputElement).value).toBe("ann@example.com"));
    await fill(t("newPassword"), "new-password");
    await fill(t("confirmPassword"), "different");
    await submit(t("newPassword"));
    expect((await screen.findByRole("alert")).textContent).toBe(t("passwordsMismatch"));
    expect(posts("/auth/reset-password")).toHaveLength(0);

    await fill(t("confirmPassword"), "new-password");
    await submit(t("newPassword"));
    expect((await screen.findByRole("status")).textContent).toBe(t("passwordResetDone"));
    expect(posts("/auth/reset-password")[0]?.body).toEqual({ token: "a/b", email: "ann@example.com", password: "new-password" });
    expect(router.path).toBe("/login");
  });

  it("keeps the reset form open when the token is rejected", async () => {
    route("/reset-password/expired", "?email=ann@example.com");
    handlers["POST /auth/reset-password"] = () => fail(422, "invalid_token", "The reset link is invalid.");
    render(Login);
    await fill(t("newPassword"), "new-password");
    await fill(t("confirmPassword"), "new-password");
    await submit(t("newPassword"));
    expect((await screen.findByRole("alert")).textContent).toBe("The reset link is invalid.");
    expect(router.path).toBe("/reset-password/expired");
  });
});

describe("profile", () => {
  async function openProfile() {
    route("/profile");
    const view = render(Profile);
    await screen.findByRole("heading", { level: 1 });
    await waitFor(() => expect(view.container.querySelector(".skeleton")).toBeNull());
    return view.container;
  }

  it("saves profile details", async () => {
    await openProfile();
    await fill(t("displayName"), "Ann Smith");
    const form = (screen.getByLabelText(t("displayName")) as HTMLInputElement).closest("form")!;
    await fireEvent.submit(form);
    await waitFor(() => expect(app.toasts.map((x) => x.text)).toContain(t("saved")));
    expect(calls.find((c) => c.method === "PATCH")).toMatchObject({
      path: "/profile",
      body: { displayName: "Ann Smith", email: "ann@example.com", locale: "en", timezone: "UTC" },
      csrf: "initial-csrf",
    });
  });

  it("changes the password and uses the rotated CSRF token", async () => {
    handlers["POST /profile/password"] = () => ({ ok: true, csrf: "rotated-csrf" });
    const container = await openProfile();
    const button = screen.getByRole("button", { name: t("updatePassword") });
    const form = button.closest("form") as HTMLFormElement;
    await fill(t("currentPassword"), "old-password", form);
    await fill(t("newPassword"), "new-password", form);
    await fill(t("confirmPassword"), "mismatch", form);
    await fireEvent.submit(form);
    expect(app.toasts.some((x) => x.error && x.text === t("passwordsMismatch"))).toBe(true);
    expect(posts("/profile/password")).toHaveLength(0);

    await fill(t("confirmPassword"), "new-password", form);
    await fireEvent.submit(form);
    await waitFor(() => expect(app.toasts.map((x) => x.text)).toContain(t("passwordUpdated")));
    expect(posts("/profile/password")[0]).toMatchObject({
      body: { currentPassword: "old-password", newPassword: "new-password" },
      csrf: "initial-csrf",
    });
    for (const input of Array.from(form.querySelectorAll("input"))) expect(input.value).toBe("");

    await click(t("enableTwoFactor"), container);
    await waitFor(() => expect(posts("/profile/two-factor/enable")[0]?.csrf).toBe("rotated-csrf"));
  });

  it("reports a rejected password change and keeps the entered values", async () => {
    handlers["POST /profile/password"] = () => fail(403, "invalid_password", "Current password is incorrect.");
    await openProfile();
    const form = screen.getByRole("button", { name: t("updatePassword") }).closest("form") as HTMLFormElement;
    await fill(t("currentPassword"), "wrong", form);
    await fill(t("newPassword"), "new-password", form);
    await fill(t("confirmPassword"), "new-password", form);
    await fireEvent.submit(form);
    await waitFor(() => expect(app.toasts.some((x) => x.error && x.text === "Current password is incorrect.")).toBe(true));
    expect((within(form).getByLabelText(t("currentPassword")) as HTMLInputElement).value).toBe("wrong");
  });

  it("changes the email and clears the current password", async () => {
    await openProfile();
    const form = screen.getByRole("button", { name: t("updateEmail") }).closest("form") as HTMLFormElement;
    await fill(t("newEmail"), " new@example.com ", form);
    await fill(t("currentPassword"), "current", form);
    await fireEvent.submit(form);
    await waitFor(() => expect(app.toasts.map((x) => x.text)).toContain(t("emailUpdated")));
    expect(posts("/profile/email")[0]?.body).toEqual({ currentPassword: "current", email: "new@example.com" });
    expect((screen.getByLabelText(t("email")) as HTMLInputElement).value).toBe("new@example.com");
    expect((within(form).getByLabelText(t("currentPassword")) as HTMLInputElement).value).toBe("");
  });

  it("sets up, verifies and disables two-factor authentication", async () => {
    const container = await openProfile();
    await click(t("enableTwoFactor"));
    expect(await screen.findByText("SECRET123")).toBeTruthy();

    handlers["POST /profile/two-factor/confirm"] = () => fail(422, "invalid_code", "The verification code is invalid.");
    await fill(t("twoFactorCode"), " 111111 ");
    await click(t("confirmTwoFactor"));
    await waitFor(() => expect(app.toasts.some((x) => x.error && x.text === "The verification code is invalid.")).toBe(true));
    expect(screen.getByText("SECRET123")).toBeTruthy();

    delete handlers["POST /profile/two-factor/confirm"];
    await fill(t("twoFactorCode"), " 123456 ");
    await click(t("confirmTwoFactor"));
    await waitFor(() => expect(container.textContent).toContain("code-one"));
    expect(posts("/profile/two-factor/confirm").map((c) => c.body)).toEqual([{ code: "111111" }, { code: "123456" }]);
    expect(screen.getByText(t("twoFactorEnabled"))).toBeTruthy();

    await click(t("regenerateRecoveryCodes"));
    await waitFor(() => expect(container.textContent).toContain("new-one"));
    expect(container.textContent).not.toContain("code-one");

    await click(t("disableTwoFactor"));
    expect(await screen.findByRole("button", { name: t("enableTwoFactor") })).toBeTruthy();
    expect(container.textContent).not.toContain("new-one");
  });

  it("hides account security controls when the identity provider manages them", async () => {
    canChange = false;
    await openProfile();
    expect(screen.queryByRole("button", { name: t("updatePassword") })).toBeNull();
    expect(screen.queryByRole("button", { name: t("updateEmail") })).toBeNull();
    expect(screen.queryByRole("button", { name: t("enableTwoFactor") })).toBeNull();
  });

  it("loads the profile screen and its settings mode through the generated screen", async () => {
    route("/profile");
    const view = render(ProfileScreen);
    expect(await screen.findByRole("heading", { name: t("profile"), level: 1 })).toBeTruthy();
    await waitFor(() => expect((screen.getByLabelText(t("displayName")) as HTMLInputElement).value).toBe("Ann"));
    await view.rerender({ mode: "settings" });
    expect(await screen.findByRole("heading", { name: t("settings"), level: 1 })).toBeTruthy();
    await waitFor(() => expect(calls.some((c) => c.path === "/settings")).toBe(true));
  });
});

describe("social accounts", () => {
  const originalLocation = Object.getOwnPropertyDescriptor(window, "location")!;
  let assign: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    assign = vi.fn();
    Object.defineProperty(window, "location", {
      configurable: true,
      value: {
        ...originalLocation,
        href: window.location.href,
        pathname: window.location.pathname,
        search: "",
        origin: window.location.origin,
        assign,
      },
    });
  });

  afterEach(() => {
    Object.defineProperty(window, "location", originalLocation);
  });

  function setSearch(search: string) {
    (window.location as unknown as { search: string }).search = search;
  }

  it("starts social sign-in through browser navigation", async () => {
    render(Login);
    await click("Sign in with Google");
    expect(assign).toHaveBeenCalledWith(base + "/api/auth/social/google/redirect");
  });

  it("connects a provider and redirects to its authorization URL", async () => {
    handlers["POST /profile/social/github/connect"] = () => ({ url: "https://github.example/authorize" });
    render(SocialAccounts);
    await click(t("socialConnect").replace("{provider}", "GitHub"));
    await waitFor(() => expect(assign).toHaveBeenCalledWith("https://github.example/authorize"));
    expect(posts("/profile/social/github/connect")[0]?.csrf).toBe("initial-csrf");
  });

  it("shows connection errors without navigating", async () => {
    handlers["POST /profile/social/google/connect"] = () => fail(403, "social_impersonation", "Forbidden");
    render(SocialAccounts);
    await click(t("socialConnect").replace("{provider}", "Google"));
    expect((await screen.findByRole("alert")).textContent).toBe(socialError("social_impersonation"));
    expect(assign).not.toHaveBeenCalled();
  });

  it("disconnects the linked account and notifies the parent", async () => {
    linked = "github";
    setSearch("?socialLinked=1");
    const onchange = vi.fn();
    render(SocialAccounts, { props: { onchange } });
    expect((await screen.findByRole("status")).textContent).toBe(t("socialLinkSuccess"));
    await click(t("socialDisconnect"));
    await waitFor(() => expect(onchange).toHaveBeenCalledWith("local"));
    expect((await screen.findByRole("status")).textContent).toBe(t("socialUnlinkSuccess"));
    expect(screen.getByRole("button", { name: t("socialConnect").replace("{provider}", "Google") })).toBeTruthy();
    expect(posts("/profile/social/disconnect")).toHaveLength(1);
  });

  it("shows the callback error after linking fails", async () => {
    setSearch("?socialError=social_email_taken");
    render(SocialAccounts);
    expect((await screen.findByRole("alert")).textContent).toBe(socialError("social_email_taken"));
  });
});

describe("password confirmation from account screens", () => {
  beforeEach(() => {
    HTMLDialogElement.prototype.showModal = function () { this.open = true; };
    HTMLDialogElement.prototype.close = function () { this.open = false; };
  });

  it("confirms the password and retries disabling two-factor authentication once", async () => {
    twoFactorEnabled = true;
    let confirmed = false;
    handlers["POST /auth/confirm"] = (call) => {
      confirmed = (call.body as { password: string }).password === "correct";
      return confirmed ? { confirmed: true } : fail(401, "invalid_credentials", "Invalid password.");
    };
    handlers["POST /profile/two-factor/disable"] = () =>
      confirmed ? { ok: true } : fail(403, "password_confirmation_required", "Confirm your password");
    render(Profile);
    render(PasswordConfirmation);
    await click(t("disableTwoFactor"));
    const dialog = await waitFor(() => {
      const d = document.querySelector("dialog[open]") as HTMLElement | null;
      expect(d).not.toBeNull();
      return d!;
    });
    await fill(t("password"), "correct", dialog);
    await fireEvent.submit(within(dialog).getByLabelText(t("password")).closest("form")!);
    expect(await screen.findByRole("button", { name: t("enableTwoFactor") })).toBeTruthy();
    expect(posted().map((c) => c.path)).toEqual([
      "/profile/two-factor/disable",
      "/auth/confirm",
      "/profile/two-factor/disable",
    ]);
    expect(posts("/auth/confirm")[0]?.body).toEqual({ password: "correct" });
  });

  it("keeps the social account linked when confirmation is cancelled", async () => {
    linked = "github";
    handlers["POST /profile/social/disconnect"] = () =>
      fail(403, "password_confirmation_required", "Confirm your password");
    const onchange = vi.fn();
    render(SocialAccounts, { props: { onchange } });
    render(PasswordConfirmation);
    await click(t("socialDisconnect"));
    await click(t("cancel"));
    expect((await screen.findByRole("alert")).textContent).toBe(socialError("password_confirmation_required"));
    expect(posts("/profile/social/disconnect")).toHaveLength(1);
    expect(onchange).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: t("socialDisconnect") })).toBeTruthy();
  });
});
