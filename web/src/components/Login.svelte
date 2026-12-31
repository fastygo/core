<script lang="ts">
  import { api, ApiError, base } from "../lib/api";
  import { socialError, socialText, type SocialProvider } from "../lib/social";
  import { t, loadMeta } from "../lib/state.svelte";
  import { router, navigate } from "../lib/router.svelte";
  import Icon from "../lib/Icon.svelte";
  import { Button, Input, Label, Form } from "@fastygo/core-ui";

  type ViewMode = "login" | "two-factor" | "forgot" | "reset";

  let username = $state("");
  let password = $state("");
  let remember = $state(false);
  let code = $state("");
  let useRecovery = $state(false);
  let forgotEmail = $state("");
  let resetEmail = $state("");
  let resetToken = $state("");
  let newPassword = $state("");
  let confirmPassword = $state("");

  let view = $state<ViewMode>("login");
  let error = $state("");
  let notice = $state("");
  let busy = $state(false);
  let dev = $state(false);
  let enabled = $state(true);
  let supportsRemember = $state(true);
  let supportsReset = $state(true);
  let socialProviders = $state.raw<SocialProvider[]>([]);
  let socialErrorCode = $state(new URLSearchParams(window.location.search).get("socialError") ?? "");
  const loginError = $derived(error || (socialErrorCode ? socialError(socialErrorCode) : ""));

  $effect(() => {
    api<{ dev: boolean; password: string[]; remember?: boolean; passwordReset?: boolean; social?: SocialProvider[] }>("/auth/options")
      .then((o) => {
        dev = o.dev;
        enabled = (o.password ?? []).length > 0;
        supportsRemember = o.remember ?? true;
        supportsReset = o.passwordReset ?? true;
        socialProviders = o.social ?? [];
      })
      .catch(() => {});
  });

  $effect(() => {
    if (router.path.startsWith("/reset-password/")) {
      resetToken = decodeURIComponent(router.path.slice("/reset-password/".length));
      try {
        const q = new URLSearchParams(window.location.search);
        resetEmail = q.get("email") ?? "";
      } catch {}
      view = "reset";
    } else if (router.path === "/two-factor-challenge") {
      view = "two-factor";
    }
  });

  async function submitLogin(e: SubmitEvent) {
    e.preventDefault();
    socialErrorCode = "";
    busy = true;
    error = "";
    notice = "";
    try {
      const out = await api<{ twoFactorRequired?: boolean }>("/auth/login", {
        method: "POST",
        json: { username, password, remember },
      });
      if (out?.twoFactorRequired) {
        code = "";
        useRecovery = false;
        view = "two-factor";
        return;
      }
      await loadMeta();
      navigate("/", true);
    } catch (err) {
      error = err instanceof ApiError ? err.message : String(err);
    } finally {
      busy = false;
    }
  }

  async function submitTwoFactor(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = "";
    try {
      const payload = useRecovery ? { recoveryCode: code.trim() } : { code: code.trim() };
      await api("/auth/two-factor-challenge", { method: "POST", json: payload });
      await loadMeta();
      navigate("/", true);
    } catch (err) {
      error = err instanceof ApiError ? err.message : String(err);
    } finally {
      busy = false;
    }
  }

  async function submitForgot(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = "";
    notice = "";
    try {
      await api("/auth/forgot-password", { method: "POST", json: { email: forgotEmail.trim() } });
      notice = t("resetLinkSent");
    } catch (err) {
      error = err instanceof ApiError ? err.message : String(err);
    } finally {
      busy = false;
    }
  }

  async function submitReset(e: SubmitEvent) {
    e.preventDefault();
    error = "";
    notice = "";
    if (newPassword !== confirmPassword) {
      error = t("passwordsMismatch");
      return;
    }
    busy = true;
    try {
      await api("/auth/reset-password", {
        method: "POST",
        json: { token: resetToken, email: resetEmail.trim(), password: newPassword },
      });
      newPassword = "";
      confirmPassword = "";
      notice = t("passwordResetDone");
      view = "login";
      navigate("/login", true);
    } catch (err) {
      error = err instanceof ApiError ? err.message : String(err);
    } finally {
      busy = false;
    }
  }
</script>

<div class="login">
  {#if view === "two-factor"}
    <Form class="card" onsubmit={submitTwoFactor}>
      <div class="card-body stack">
        <div class="brand" style="padding: 0"><span class="logo"><Icon name="layers" /></span><span>Adminity</span></div>
        <h1 style="margin: 0; font-size: 20px">{t("twoFactorTitle")}</h1>
        <div class="field">
          <Label for="totp-code">{useRecovery ? t("twoFactorRecoveryCode") : t("twoFactorCode")}</Label>
          <Input
            id="totp-code"
            name="code"
            autocomplete={useRecovery ? "off" : "one-time-code"}
            value={code}
            oninput={(e: Event & { currentTarget: HTMLInputElement }) => (code = e.currentTarget.value)}
            required
          />
        </div>
        {#if error}<p class="error" role="alert" style="color: var(--destructive); margin: 0">{error}</p>{/if}
        <Button class="primary" type="submit" disabled={busy}>{t("verify")}</Button>
        <div class="row" style="justify-content: space-between">
          <button type="button" class="link" onclick={() => { useRecovery = !useRecovery; code = ""; error = ""; }}>
            {useRecovery ? t("useAuthenticatorCode") : t("useRecoveryCode")}
          </button>
          <button type="button" class="link" onclick={() => { view = "login"; error = ""; }}>
            {t("backToSignIn")}
          </button>
        </div>
      </div>
    </Form>
  {:else if view === "forgot"}
    <Form class="card" onsubmit={submitForgot}>
      <div class="card-body stack">
        <div class="brand" style="padding: 0"><span class="logo"><Icon name="layers" /></span><span>Adminity</span></div>
        <h1 style="margin: 0; font-size: 20px">{t("resetPassword")}</h1>
        <div class="field">
          <Label for="forgot-email">{t("email")}</Label>
          <Input
            id="forgot-email"
            name="email"
            type="email"
            autocomplete="email"
            value={forgotEmail}
            oninput={(e: Event & { currentTarget: HTMLInputElement }) => (forgotEmail = e.currentTarget.value)}
            required
          />
        </div>
        {#if notice}<p class="muted" role="status" style="margin: 0">{notice}</p>{/if}
        {#if error}<p class="error" role="alert" style="color: var(--destructive); margin: 0">{error}</p>{/if}
        <Button class="primary" type="submit" disabled={busy}>{t("sendResetLink")}</Button>
        <button type="button" class="link" onclick={() => { view = "login"; error = ""; notice = ""; }}>
          {t("backToSignIn")}
        </button>
      </div>
    </Form>
  {:else if view === "reset"}
    <Form class="card" onsubmit={submitReset}>
      <div class="card-body stack">
        <div class="brand" style="padding: 0"><span class="logo"><Icon name="layers" /></span><span>Adminity</span></div>
        <h1 style="margin: 0; font-size: 20px">{t("resetPassword")}</h1>
        <div class="field">
          <Label for="reset-email">{t("email")}</Label>
          <Input
            id="reset-email"
            name="email"
            type="email"
            autocomplete="email"
            value={resetEmail}
            oninput={(e: Event & { currentTarget: HTMLInputElement }) => (resetEmail = e.currentTarget.value)}
            required
          />
        </div>
        <div class="field">
          <Label for="reset-password">{t("newPassword")}</Label>
          <Input
            id="reset-password"
            name="password"
            type="password"
            autocomplete="new-password"
            value={newPassword}
            oninput={(e: Event & { currentTarget: HTMLInputElement }) => (newPassword = e.currentTarget.value)}
            required
          />
        </div>
        <div class="field">
          <Label for="reset-confirm">{t("confirmPassword")}</Label>
          <Input
            id="reset-confirm"
            name="confirmPassword"
            type="password"
            autocomplete="new-password"
            value={confirmPassword}
            oninput={(e: Event & { currentTarget: HTMLInputElement }) => (confirmPassword = e.currentTarget.value)}
            required
          />
        </div>
        {#if error}<p class="error" role="alert" style="color: var(--destructive); margin: 0">{error}</p>{/if}
        <Button class="primary" type="submit" disabled={busy}>{t("resetPassword")}</Button>
        <button type="button" class="link" onclick={() => { view = "login"; error = ""; navigate("/login", true); }}>
          {t("backToSignIn")}
        </button>
      </div>
    </Form>
  {:else}
    <Form class="card" onsubmit={submitLogin}>
      <div class="card-body stack">
        <div class="brand" style="padding: 0"><span class="logo"><Icon name="layers" /></span><span>Adminity</span></div>
        <h1 style="margin: 0; font-size: 20px">{t("signIn")}</h1>
        <p class="muted" style="margin: 0">{dev ? t("devHint") : enabled ? "" : t("prodHint")}</p>
        {#if notice}<p class="muted" role="status" style="margin: 0">{notice}</p>{/if}
        <div class="field">
          <Label for="username">{t("username")}</Label>
          <Input id="username" name="username" autocomplete="username" value={username} oninput={(e: Event & { currentTarget: HTMLInputElement }) => (username = e.currentTarget.value)} required />
        </div>
        <div class="field">
          <Label for="password">{t("password")}</Label>
          <Input id="password" name="password" type="password" autocomplete="current-password" value={password} oninput={(e: Event & { currentTarget: HTMLInputElement }) => (password = e.currentTarget.value)} required />
        </div>
        {#if supportsRemember}
          <label class="row" for="remember" style="gap: 8px; cursor: pointer">
            <input id="remember" name="remember" type="checkbox" bind:checked={remember} />
            <span>{t("keepSignedIn")}</span>
          </label>
        {/if}
        {#if loginError}<p class="error" role="alert" style="color: var(--destructive); margin: 0">{loginError}</p>{/if}
        <Button class="primary" type="submit" disabled={busy || !enabled}>{t("signIn")}</Button>
        {#if socialProviders.length > 0}
          <div class="stack" data-social-login style="gap: 8px">
            <p class="muted" style="margin: 0; text-align: center">{t("socialOr")}</p>
            {#each socialProviders as p (p.name)}
              <Button type="button" data-social-provider={p.name} disabled={busy} onclick={() => window.location.assign(base + "/api/auth/social/" + encodeURIComponent(p.name) + "/redirect")}>
                {socialText("socialSignInWith", p.label)}
              </Button>
            {/each}
          </div>
        {/if}
        {#if supportsReset && enabled}
          <button type="button" class="link" onclick={() => { view = "forgot"; error = ""; notice = ""; }}>
            {t("forgotPassword")}
          </button>
        {/if}
      </div>
    </Form>
  {/if}
</div>
