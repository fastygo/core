import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "../../../../web/node_modules/@testing-library/svelte";
import ChangePassword from "./ChangePassword.svelte";
import ChangeEmail from "./ChangeEmail.svelte";
import TwoFactorSettings from "./TwoFactorSettings.svelte";
import AccountSecurity from "./AccountSecurity.svelte";
import { AuthError, createAuthClient } from "../client";
import { createSecuritySettingsController } from "../security-settings";

const labels: Record<string, string> = {
  changePassword: "Change password",
  currentPassword: "Current password",
  newPassword: "New password",
  confirmPassword: "Confirm password",
  updatePassword: "Update password",
  passwordsMismatch: "Passwords do not match.",
  changeEmail: "Change email",
  newEmail: "New email",
  updateEmail: "Update email",
  twoFactorTitle: "Two-factor authentication",
  twoFactorEnabled: "Two-factor authentication is enabled.",
  twoFactorDisabled: "Two-factor authentication is disabled.",
  twoFactorScanHint: "Scan the QR code.",
  twoFactorManualSecret: "Or enter this secret.",
  twoFactorCode: "Verification code",
  enableTwoFactor: "Enable two-factor authentication",
  confirmTwoFactor: "Confirm",
  disableTwoFactor: "Disable two-factor authentication",
  regenerateRecoveryCodes: "Regenerate recovery codes",
  recoveryCodesTitle: "Recovery codes",
  recoveryCodesHint: "Store these codes safely.",
  copyCodes: "Copy codes",
  copied: "Copied",
  socialTitle: "Social accounts",
  socialNone: "No social account is connected.",
  socialConnected: "Connected to {provider}",
  socialConnect: "Connect {provider}",
  socialDisconnect: "Disconnect",
};
const t = (key: string) => labels[key] ?? key;

function securityClient(overrides: Record<string, unknown> = {}) {
  return {
    changePassword: vi.fn(async () => ({ ok: true as const, csrf: "next" })),
    changeEmail: vi.fn(async (input: { email: string }) => ({ ok: true as const, email: input.email })),
    enableTwoFactor: vi.fn(async () => ({ secret: "SECRET123", otpauthUrl: "otpauth://totp/x", qrSvg: "<svg></svg>" })),
    confirmTwoFactor: vi.fn(async () => ({ ok: true as const, recoveryCodes: ["code-one", "code-two"] })),
    disableTwoFactor: vi.fn(async () => ({ ok: true as const })),
    regenerateRecoveryCodes: vi.fn(async () => ({ recoveryCodes: ["new-one"] })),
    socialStatus: vi.fn(async () => ({ linked: "", label: "", providers: [{ name: "google", label: "Google" }] })),
    connectSocial: vi.fn(async () => ({ url: "https://google.example/authorize" })),
    disconnectSocial: vi.fn(async () => ({ ok: true as const, linked: "" as const })),
    ...overrides,
  } as any;
}

async function fill(label: string, value: string, scope: HTMLElement = document.body) {
  await fireEvent.input(within(scope).getByLabelText(label), { target: { value } });
}

afterEach(() => cleanup());

describe("ChangePassword widget", () => {
  it("requires every password field and changes the password", async () => {
    const client = securityClient();
    const onsuccess = vi.fn();
    render(ChangePassword, { props: { client, t, onsuccess } });
    for (const label of ["Current password", "New password", "Confirm password"]) {
      expect((screen.getByLabelText(label) as HTMLInputElement).required).toBe(true);
    }
    await fill("Current password", "old");
    await fill("New password", "new-password");
    await fill("Confirm password", "new-password");
    await fireEvent.submit(screen.getByLabelText("Current password").closest("form")!);
    await waitFor(() => expect(onsuccess).toHaveBeenCalledWith("changePassword"));
    expect(client.changePassword).toHaveBeenCalledWith({ currentPassword: "old", newPassword: "new-password" });
    for (const label of ["Current password", "New password", "Confirm password"]) {
      expect((screen.getByLabelText(label) as HTMLInputElement).value).toBe("");
    }
  });

  it("describes a mismatch and a rejected change with aria-describedby", async () => {
    const client = securityClient({
      changePassword: vi.fn(async () => {
        throw new AuthError(403, "invalid_password", "Current password is incorrect.");
      }),
    });
    const onerror = vi.fn();
    render(ChangePassword, { props: { client, t, onerror } });
    const form = screen.getByLabelText("Current password").closest("form")!;
    await fill("New password", "a");
    await fill("Confirm password", "b");
    await fireEvent.submit(form);
    let alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("Passwords do not match.");
    expect(screen.getByLabelText("Confirm password").getAttribute("aria-describedby")).toBe(alert.id);
    expect(client.changePassword).not.toHaveBeenCalled();

    await fill("Confirm password", "a");
    await fireEvent.submit(form);
    await waitFor(() => expect(screen.getByRole("alert").textContent).toBe("Current password is incorrect."));
    alert = screen.getByRole("alert");
    for (const label of ["Current password", "New password", "Confirm password"]) {
      const input = screen.getByLabelText(label);
      expect(input.getAttribute("aria-describedby")).toBe(alert.id);
      expect(input.getAttribute("aria-invalid")).toBe("true");
    }
    expect(onerror).toHaveBeenCalledWith(expect.objectContaining({ code: "invalid_password" }), "changePassword");
  });
});

describe("ChangeEmail widget", () => {
  it("prefills the current email, requires both fields and reports the trimmed email", async () => {
    const client = securityClient();
    const onsuccess = vi.fn();
    render(ChangeEmail, { props: { client, t, email: "ann@example.com", onsuccess } });
    const email = screen.getByLabelText("New email") as HTMLInputElement;
    expect(email.value).toBe("ann@example.com");
    expect(email.required).toBe(true);
    expect((screen.getByLabelText("Current password") as HTMLInputElement).required).toBe(true);
    await fill("New email", " new@example.com ");
    await fill("Current password", "current");
    await fireEvent.submit(email.closest("form")!);
    await waitFor(() => expect(onsuccess).toHaveBeenCalledWith("new@example.com"));
    expect(client.changeEmail).toHaveBeenCalledWith({ currentPassword: "current", email: "new@example.com" });
    expect((screen.getByLabelText("Current password") as HTMLInputElement).value).toBe("");
    expect(email.value).toBe("new@example.com");
  });

  it("describes a rejected email change", async () => {
    const client = securityClient({
      changeEmail: vi.fn(async () => {
        throw new AuthError(422, "email_taken", "This email is already used.");
      }),
    });
    render(ChangeEmail, { props: { client, t } });
    await fill("Current password", "current");
    await fireEvent.submit(screen.getByLabelText("New email").closest("form")!);
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("This email is already used.");
    expect(screen.getByLabelText("New email").getAttribute("aria-describedby")).toBe(alert.id);
    expect(screen.getByLabelText("Current password").getAttribute("aria-describedby")).toBe(alert.id);
  });
});

describe("TwoFactorSettings widget", () => {
  it("enables, confirms, regenerates and disables two-factor authentication", async () => {
    const client = securityClient();
    const onsuccess = vi.fn();
    const { container } = render(TwoFactorSettings, { props: { client, t, onsuccess } });
    await fireEvent.click(screen.getByRole("button", { name: "Enable two-factor authentication" }));
    expect(await screen.findByText("SECRET123")).toBeTruthy();
    const code = screen.getByLabelText("Verification code") as HTMLInputElement;
    expect(code.required).toBe(true);
    await fill("Verification code", " 123456 ");
    await fireEvent.submit(code.closest("form")!);
    await waitFor(() => expect(container.textContent).toContain("code-one"));
    expect(client.confirmTwoFactor).toHaveBeenCalledWith({ code: "123456" });
    expect(screen.getByText(labels.twoFactorEnabled)).toBeTruthy();

    await fireEvent.click(screen.getByRole("button", { name: "Regenerate recovery codes" }));
    await waitFor(() => expect(container.textContent).toContain("new-one"));
    expect(container.textContent).not.toContain("code-one");

    await fireEvent.click(screen.getByRole("button", { name: "Disable two-factor authentication" }));
    expect(await screen.findByRole("button", { name: "Enable two-factor authentication" })).toBeTruthy();
    expect(container.textContent).not.toContain("new-one");
    expect(onsuccess.mock.calls.map((c) => c[0])).toEqual([
      "enableTwoFactor",
      "confirmTwoFactor",
      "regenerateRecoveryCodes",
      "disableTwoFactor",
    ]);
  });

  it("describes an invalid verification code", async () => {
    const client = securityClient({
      confirmTwoFactor: vi.fn(async () => {
        throw new AuthError(422, "invalid_code", "The verification code is invalid.");
      }),
    });
    render(TwoFactorSettings, { props: { client, t } });
    await fireEvent.click(screen.getByRole("button", { name: "Enable two-factor authentication" }));
    await screen.findByText("SECRET123");
    await fill("Verification code", "000000");
    await fireEvent.submit(screen.getByLabelText("Verification code").closest("form")!);
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("The verification code is invalid.");
    expect(screen.getByLabelText("Verification code").getAttribute("aria-describedby")).toBe(alert.id);
    expect(screen.getByText("SECRET123")).toBeTruthy();
  });

  it("starts enabled when the host says two-factor authentication is on", () => {
    render(TwoFactorSettings, { props: { client: securityClient(), t, twoFactorEnabled: true } });
    expect(screen.getByRole("button", { name: "Disable two-factor authentication" })).toBeTruthy();
  });
});

describe("AccountSecurity widget", () => {
  it("shares one controller and hides sections the host disables", async () => {
    const client = securityClient();
    const controller = createSecuritySettingsController(client, { email: "ann@example.com" });
    const { rerender } = render(AccountSecurity, { props: { client, controller, t, email: "ann@example.com" } });
    expect(screen.getByRole("button", { name: "Update password" })).toBeTruthy();
    expect((screen.getByLabelText("New email") as HTMLInputElement).value).toBe("ann@example.com");
    expect(await screen.findByRole("button", { name: "Connect Google" })).toBeTruthy();
    await rerender({ client, controller, t, canChangePassword: false, canChangeEmail: false });
    expect(screen.queryByRole("button", { name: "Update password" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Update email" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Enable two-factor authentication" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Connect Google" })).toBeNull();
  });
});

describe("standalone host using only handlers.Mount routes", () => {
  it("loads account security state from me and social status and drives the widgets", async () => {
    const mountRoutes = new Set([
      "GET /api/auth/me",
      "GET /api/auth/options",
      "GET /api/profile/social",
      "POST /api/profile/password",
      "POST /api/profile/email",
      "POST /api/profile/two-factor/enable",
      "POST /api/profile/two-factor/confirm",
      "POST /api/profile/two-factor/disable",
      "POST /api/profile/two-factor/recovery-codes",
      "POST /api/profile/social/google/connect",
      "POST /api/profile/social/disconnect",
    ]);
    const seen: string[] = [];
    let twoFactorEnabled = false;
    let email = "ann@example.com";
    const fetchMock = vi.fn(async (input: string, init: RequestInit = {}) => {
      const url = new URL(input, "http://localhost");
      const key = (init.method ?? "GET") + " " + url.pathname;
      seen.push(key);
      const reply = (status: number, body: unknown) =>
        new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
      if (!mountRoutes.has(key)) return reply(404, { error: { code: "not_found", message: "Not found." } });
      const body = init.body ? JSON.parse(String(init.body)) : {};
      switch (key) {
        case "GET /api/auth/me":
          return reply(200, { user: { id: "1", username: "ann", name: "Ann", role: "user", email, twoFactorEnabled }, csrf: "csrf-1" });
        case "GET /api/profile/social":
          return reply(200, { linked: "", label: "", providers: [{ name: "google", label: "Google" }] });
        case "POST /api/profile/email":
          email = body.email;
          return reply(200, { ok: true, email });
        case "POST /api/profile/two-factor/enable":
          return reply(200, { secret: "SECRET123", otpauthUrl: "otpauth://totp/x", qrSvg: "<svg></svg>" });
        case "POST /api/profile/two-factor/confirm":
          twoFactorEnabled = true;
          return reply(200, { ok: true, recoveryCodes: ["code-one"] });
        case "POST /api/profile/password":
          return reply(200, { ok: true, csrf: "csrf-2" });
        default:
          return reply(200, { ok: true });
      }
    });

    let csrf = "";
    const client = createAuthClient({
      base: "",
      fetch: fetchMock as any,
      getCsrf: () => csrf,
      setCsrf: (token) => { csrf = token; },
    });

    // A standalone page reads the current account from GET /api/auth/me.
    const me = await client.me();
    expect(csrf).toBe("csrf-1");
    const { container } = render(AccountSecurity, {
      props: {
        client,
        t,
        email: me.user.email ?? "",
        twoFactorEnabled: Boolean(me.user.twoFactorEnabled),
      },
    });
    expect(await screen.findByRole("button", { name: "Connect Google" })).toBeTruthy();
    expect((screen.getByLabelText("New email") as HTMLInputElement).value).toBe("ann@example.com");

    await fill("Current password", "old", screen.getByRole("button", { name: "Update password" }).closest("form")!);
    const pwForm = screen.getByRole("button", { name: "Update password" }).closest("form")!;
    await fill("New password", "new-password", pwForm);
    await fill("Confirm password", "new-password", pwForm);
    await fireEvent.submit(pwForm);
    await waitFor(() => expect(csrf).toBe("csrf-2"));

    const emailForm = screen.getByRole("button", { name: "Update email" }).closest("form")!;
    await fill("New email", "new@example.com", emailForm);
    await fill("Current password", "new-password", emailForm);
    await fireEvent.submit(emailForm);
    await waitFor(() => expect(email).toBe("new@example.com"));

    await fireEvent.click(screen.getByRole("button", { name: "Enable two-factor authentication" }));
    await screen.findByText("SECRET123");
    await fill("Verification code", "123456");
    await fireEvent.submit(screen.getByLabelText("Verification code").closest("form")!);
    await waitFor(() => expect(container.textContent).toContain("code-one"));

    expect(seen).toContain("GET /api/profile/social");
    for (const key of seen) expect(mountRoutes.has(key)).toBe(true);
    const posts = fetchMock.mock.calls.filter(([, init]) => (init as RequestInit)?.method === "POST");
    for (const [, init] of posts) expect(new Headers((init as RequestInit).headers).get("X-CSRF-Token")).toBeTruthy();
  });
});
