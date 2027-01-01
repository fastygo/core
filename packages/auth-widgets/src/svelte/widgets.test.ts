import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "../../../../web/node_modules/@testing-library/svelte";
import SocialAccounts from "./SocialAccounts.svelte";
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
