import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "../../../../web/node_modules/@testing-library/svelte";
import SocialAccounts from "./SocialAccounts.svelte";
import Login from "./Login.svelte";
import { AuthError } from "../client";

const labels: Record<string, string> = {
  socialTitle: "Social accounts",
  socialNone: "No social account is connected.",
  socialConnected: "Connected to {provider}",
  socialConnect: "Connect {provider}",
  socialDisconnect: "Disconnect",
  socialLinkSuccess: "Social account connected.",
  socialUnlinkSuccess: "Social account disconnected.",
  socialErrImpersonation: "Social sign-in is unavailable while impersonating.",
  socialErrEmailTaken: "This email is already used.",
  socialErrFailed: "Social sign-in failed.",
};
const t = (key: string) => labels[key] ?? key;
const providers = [
  { name: "google", label: "Google" },
  { name: "github", label: "GitHub" },
];

function client(overrides: Partial<Record<"socialStatus" | "connectSocial" | "disconnectSocial", unknown>> = {}) {
  return {
    socialStatus: vi.fn(async () => ({ linked: "", label: "", providers })),
    connectSocial: vi.fn(async () => ({ url: "https://github.example/authorize" })),
    disconnectSocial: vi.fn(async () => ({ ok: true as const, linked: "" as const })),
    ...overrides,
  } as any;
}

afterEach(() => cleanup());

describe("SocialAccounts widget", () => {
  it("renders available providers and describes connection errors", async () => {
    const c = client({
      connectSocial: vi.fn(async () => {
        throw new AuthError(403, "social_impersonation", "Forbidden");
      }),
    });
    const onredirect = vi.fn();
    render(SocialAccounts, { props: { client: c, t, search: "", onredirect } });
    const connect = await screen.findByRole("button", { name: "Connect GitHub" });
    expect(screen.getByRole("heading", { name: "Social accounts" })).toBeTruthy();
    await fireEvent.click(connect);
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe(labels.socialErrImpersonation);
    expect(alert.id).toBe("social-accounts-error");
    expect(connect.getAttribute("aria-describedby")).toBe(alert.id);
    expect(onredirect).not.toHaveBeenCalled();
  });

  it("returns the provider URL through onredirect", async () => {
    const onredirect = vi.fn();
    const c = client();
    render(SocialAccounts, { props: { client: c, t, search: "", onredirect } });
    await fireEvent.click(await screen.findByRole("button", { name: "Connect Google" }));
    await waitFor(() => expect(onredirect).toHaveBeenCalledWith("https://github.example/authorize"));
    expect(c.connectSocial).toHaveBeenCalledWith("google");
  });

  it("disconnects and announces the result", async () => {
    const c = client({
      socialStatus: vi.fn(async () => ({ linked: "github", label: "GitHub", providers })),
    });
    const onchange = vi.fn();
    render(SocialAccounts, { props: { client: c, t, search: "?socialLinked=1", onchange } });
    expect((await screen.findByRole("status")).textContent).toBe(labels.socialLinkSuccess);
    expect(screen.getByText("Connected to GitHub").getAttribute("data-social-linked")).toBe("github");
    await fireEvent.click(screen.getByRole("button", { name: "Disconnect" }));
    await waitFor(() => expect(onchange).toHaveBeenCalledWith("local"));
    expect((await screen.findByRole("status")).textContent).toBe(labels.socialUnlinkSuccess);
    expect(screen.getByRole("button", { name: "Connect Google" })).toBeTruthy();
  });

  it("shows the callback error from the query string", async () => {
    render(SocialAccounts, { props: { client: client(), t, search: "?socialError=social_email_taken" } });
    expect((await screen.findByRole("alert")).textContent).toBe(labels.socialErrEmailTaken);
  });
});

describe("Login widget", () => {
  const loginLabels: Record<string, string> = {
    signIn: "Sign in",
    username: "Username",
    password: "Password",
    keepSignedIn: "Keep me signed in",
    forgotPassword: "Forgot password?",
    socialOr: "or",
    socialSignInWith: "Sign in with {provider}",
  };
  const lt = (key: string) => loginLabels[key] ?? key;

  function loginClient() {
    return {
      options: vi.fn(async () => ({
        dev: false,
        password: ["local"],
        redirect: false,
        remember: true,
        twoFactor: true,
        passwordReset: true,
        social: [{ name: "google", label: "Google" }],
      })),
      login: vi.fn(async () => ({ user: { id: "1", username: "ann", name: "Ann", role: "user" }, csrf: "c" })),
      twoFactorChallenge: vi.fn(async () => ({ user: { id: "1", username: "ann", name: "Ann", role: "user" }, csrf: "c" })),
      forgotPassword: vi.fn(async () => ({ ok: true as const, message: "" })),
      resetPassword: vi.fn(async () => ({ ok: true as const })),
      socialLoginUrl: (provider: string) => "/admin/api/auth/social/" + provider + "/redirect",
    } as any;
  }

  it("renders required fields, the brand and describes sign-in errors", async () => {
    const client = loginClient();
    client.login = vi.fn(async () => {
      throw new AuthError(401, "invalid_credentials", "These credentials do not match.");
    });
    render(Login, { props: { client, t: lt, brand: "Adminity", path: "/login", search: "" } });
    expect(await screen.findByRole("heading", { name: "Sign in" })).toBeTruthy();
    expect(screen.getByText("Adminity")).toBeTruthy();
    const username = screen.getByLabelText("Username") as HTMLInputElement;
    const password = screen.getByLabelText("Password") as HTMLInputElement;
    expect(username.required).toBe(true);
    expect(password.required).toBe(true);
    await fireEvent.input(username, { target: { value: "ann" } });
    await fireEvent.input(password, { target: { value: "bad" } });
    await fireEvent.submit(username.closest("form")!);
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("These credentials do not match.");
    expect(username.getAttribute("aria-describedby")).toBe(alert.id);
    expect(password.getAttribute("aria-invalid")).toBe("true");
  });

  it("starts social sign-in with the client URL", async () => {
    const onredirect = vi.fn();
    render(Login, { props: { client: loginClient(), t: lt, path: "/login", search: "", onredirect } });
    await fireEvent.click(await screen.findByRole("button", { name: "Sign in with Google" }));
    expect(onredirect).toHaveBeenCalledWith("/admin/api/auth/social/google/redirect");
  });
});

import PasswordConfirmation from "./PasswordConfirmation.svelte";
import Dialog from "../../../../web/src/components/Dialog.svelte";

describe("PasswordConfirmation widget", () => {
  const labels: Record<string, string> = {
    confirmPassword: "Confirm password",
    confirmPasswordHint: "Enter your password to continue.",
    password: "Password",
    cancel: "Cancel",
    confirmPasswordInvalid: "The password is incorrect.",
  };
  const pt = (key: string) => labels[key] ?? key;

  beforeEach(() => {
    HTMLDialogElement.prototype.showModal = function () { this.open = true; };
    HTMLDialogElement.prototype.close = function () { this.open = false; };
  });

  it("opens from the registered prompt, describes invalid passwords and confirms", async () => {
    let attempts = 0;
    const client = {
      confirmPassword: vi.fn(async ({ password }: { password: string }) => {
        attempts++;
        if (password !== "correct") throw new AuthError(401, "invalid_credentials", "Invalid password.");
        return { confirmed: true as const, expiresAt: "" };
      }),
    };
    let prompt: (() => Promise<boolean>) | undefined;
    render(PasswordConfirmation, {
      props: {
        client,
        t: pt,
        dialog: Dialog,
        registerPrompt: (fn: () => Promise<boolean>) => {
          prompt = fn;
        },
      },
    });
    const pending = prompt!();
    const input = await screen.findByLabelText("Password") as HTMLInputElement;
    expect(input.required).toBe(true);
    await fireEvent.input(input, { target: { value: "wrong" } });
    await fireEvent.submit(input.closest("form")!);
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe(labels.confirmPasswordInvalid);
    expect(input.getAttribute("aria-describedby")).toBe(alert.id);
    expect(input.getAttribute("aria-invalid")).toBe("true");

    await fireEvent.input(screen.getByLabelText("Password"), { target: { value: "correct" } });
    await fireEvent.submit(screen.getByLabelText("Password").closest("form")!);
    expect(await pending).toBe(true);
    expect(attempts).toBe(2);
  });
});
