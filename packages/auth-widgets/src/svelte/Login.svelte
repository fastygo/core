<script lang="ts">
  import { onMount, untrack, type Snippet } from "svelte";
  import Button from "../../../ui/ui/button/Button.svelte";
  import Input from "../../../ui/ui/input/Input.svelte";
  import Label from "../../../ui/ui/label/Label.svelte";
  import Form from "../../../ui/ui/form/Form.svelte";
  import {
    createLoginController,
    socialErrorTranslationKey,
    type LoginState,
  } from "../headless";
  import type { AuthClient } from "../client";

  type LoginClient = Pick<
    AuthClient,
    "options" | "login" | "twoFactorChallenge" | "forgotPassword" | "resetPassword" | "socialLoginUrl"
  >;
  type Controller = ReturnType<typeof createLoginController>;

  let {
    client,
    controller,
    t,
    brand = "Adminity",
    icon,
    path = "/login",
    search = "",
    onsuccess,
    onnavigate,
    onredirect = (url: string) => window.location.assign(url),
  }: {
    client?: LoginClient;
    controller?: Controller;
    t: (key: string) => string;
    brand?: string;
    /** Brand icon, for example the panel Iconoir layers icon. */
    icon?: Snippet;
    path?: string;
    search?: string;
    /** Called after sign-in or the two-factor challenge succeeds. */
    onsuccess?: () => void | Promise<void>;
    /** Called when the reset flow returns to the sign-in route. */
    onnavigate?: (to: string) => void;
    onredirect?: (url: string) => void;
  } = $props();

  const ctrl = untrack(() =>
    controller ??
    createLoginController(client!, {
      route: { path, search },
      onAuthenticated: () => onsuccess?.(),
    }));

  let model = $state<LoginState>(ctrl.getState());
  $effect(() =>
    ctrl.subscribe((next) => {
      const resetDone = next.notice === "passwordResetDone" && model.notice !== "passwordResetDone";
      model = next;
      if (resetDone) onnavigate?.("/login");
    }),
  );

  $effect(() => {
    const route = { path, search };
    untrack(() => ctrl.syncRoute(route));
  });

  onMount(() => {
    void ctrl.loadOptions();
  });

  let username = $state("");
  let password = $state("");
  let remember = $state(false);
  let code = $state("");
  let forgotEmail = $state("");
  let resetEmail = $state("");
  let newPassword = $state("");
  let confirmPassword = $state("");

  $effect(() => {
    const email = model.resetEmail;
    untrack(() => {
      if (model.view === "reset") resetEmail = email;
    });
  });

  let previousView = untrack(() => model.view);
  $effect(() => {
    const view = model.view;
    untrack(() => {
      if (view === "two-factor" && previousView !== "two-factor") code = "";
      previousView = view;
    });
  });

  const busy = $derived(model.status === "submitting");
  const options = $derived(model.options);

  const errorText = $derived.by(() => {
    if (model.status === "error" && model.error) {
      if (model.error.code === "passwords_mismatch") return t("passwordsMismatch");
      return model.error.message;
    }
    if (model.view === "login" && model.socialError) {
      const key = socialErrorTranslationKey(model.socialError);
      return key ? t(key) : model.socialError;
    }
    return "";
  });
  const noticeText = $derived(model.notice ? t(model.notice) : "");
  const errorId = "login-error";

  const socialText = (key: string, provider = "") => t(key).replace("{provider}", provider);

  async function submitLogin(e: SubmitEvent) {
    e.preventDefault();
    await ctrl.login({ username, password, remember });
  }

  async function submitTwoFactor(e: SubmitEvent) {
    e.preventDefault();
    await ctrl.verifyTwoFactor(code);
  }

  async function submitForgot(e: SubmitEvent) {
    e.preventDefault();
    await ctrl.forgotPassword({ email: forgotEmail });
  }

  async function submitReset(e: SubmitEvent) {
    e.preventDefault();
    const ok = await ctrl.resetPassword({ email: resetEmail, password: newPassword, confirmPassword });
    if (ok) {
      newPassword = "";
      confirmPassword = "";
    }
  }

  function backToSignIn(resetRoute = false) {
    ctrl.setView("login");
    if (resetRoute) onnavigate?.("/login");
  }
</script>

<div class="login">
  {#if model.view === "two-factor"}
    <Form class="card" onsubmit={submitTwoFactor}>
      <div class="card-body stack">
        <div class="brand" style="padding: 0"><span class="logo">{#if icon}{@render icon()}{/if}</span><span>{brand}</span></div>
        <h1 style="margin: 0; font-size: 20px">{t("twoFactorTitle")}</h1>
        <div class="field">
          <Label for="totp-code">{model.useRecovery ? t("twoFactorRecoveryCode") : t("twoFactorCode")}</Label>
          <Input
            id="totp-code"
            name="code"
            autocomplete={model.useRecovery ? "off" : "one-time-code"}
            value={code}
            oninput={(e: Event & { currentTarget: HTMLInputElement }) => (code = e.currentTarget.value)}
            required
            aria-invalid={errorText ? "true" : undefined}
            aria-describedby={errorText ? errorId : undefined}
          />
        </div>
        {#if errorText}<p class="error" id={errorId} role="alert" style="color: var(--destructive); margin: 0">{errorText}</p>{/if}
        <Button class="primary" type="submit" disabled={busy}>{t("verify")}</Button>
        <div class="row" style="justify-content: space-between">
          <button type="button" class="link" onclick={() => { ctrl.setUseRecovery(!model.useRecovery); code = ""; }}>
            {model.useRecovery ? t("useAuthenticatorCode") : t("useRecoveryCode")}
          </button>
          <button type="button" class="link" onclick={() => backToSignIn()}>
            {t("backToSignIn")}
          </button>
        </div>
      </div>
    </Form>
  {:else if model.view === "forgot"}
    <Form class="card" onsubmit={submitForgot}>
      <div class="card-body stack">
        <div class="brand" style="padding: 0"><span class="logo">{#if icon}{@render icon()}{/if}</span><span>{brand}</span></div>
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
            aria-invalid={errorText ? "true" : undefined}
            aria-describedby={errorText ? errorId : undefined}
          />
        </div>
        {#if noticeText}<p class="muted" role="status" style="margin: 0">{noticeText}</p>{/if}
        {#if errorText}<p class="error" id={errorId} role="alert" style="color: var(--destructive); margin: 0">{errorText}</p>{/if}
        <Button class="primary" type="submit" disabled={busy}>{t("sendResetLink")}</Button>
        <button type="button" class="link" onclick={() => backToSignIn()}>
          {t("backToSignIn")}
        </button>
      </div>
    </Form>
  {:else if model.view === "reset"}
    <Form class="card" onsubmit={submitReset}>
      <div class="card-body stack">
        <div class="brand" style="padding: 0"><span class="logo">{#if icon}{@render icon()}{/if}</span><span>{brand}</span></div>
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
            aria-invalid={errorText ? "true" : undefined}
            aria-describedby={errorText ? errorId : undefined}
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
            aria-invalid={errorText ? "true" : undefined}
            aria-describedby={errorText ? errorId : undefined}
          />
        </div>
        {#if errorText}<p class="error" id={errorId} role="alert" style="color: var(--destructive); margin: 0">{errorText}</p>{/if}
        <Button class="primary" type="submit" disabled={busy}>{t("resetPassword")}</Button>
        <button type="button" class="link" onclick={() => backToSignIn(true)}>
          {t("backToSignIn")}
        </button>
      </div>
    </Form>
  {:else}
    <Form class="card" onsubmit={submitLogin}>
      <div class="card-body stack">
        <div class="brand" style="padding: 0"><span class="logo">{#if icon}{@render icon()}{/if}</span><span>{brand}</span></div>
        <h1 style="margin: 0; font-size: 20px">{t("signIn")}</h1>
        <p class="muted" style="margin: 0">{options.dev ? t("devHint") : options.passwordEnabled ? "" : t("prodHint")}</p>
        {#if noticeText}<p class="muted" role="status" style="margin: 0">{noticeText}</p>{/if}
        <div class="field">
          <Label for="username">{t("username")}</Label>
          <Input id="username" name="username" autocomplete="username" value={username} oninput={(e: Event & { currentTarget: HTMLInputElement }) => (username = e.currentTarget.value)} required aria-invalid={errorText ? "true" : undefined} aria-describedby={errorText ? errorId : undefined} />
        </div>
        <div class="field">
          <Label for="password">{t("password")}</Label>
          <Input id="password" name="password" type="password" autocomplete="current-password" value={password} oninput={(e: Event & { currentTarget: HTMLInputElement }) => (password = e.currentTarget.value)} required aria-invalid={errorText ? "true" : undefined} aria-describedby={errorText ? errorId : undefined} />
        </div>
        {#if options.supportsRemember}
          <label class="row" for="remember" style="gap: 8px; cursor: pointer">
            <input id="remember" name="remember" type="checkbox" bind:checked={remember} />
            <span>{t("keepSignedIn")}</span>
          </label>
        {/if}
        {#if errorText}<p class="error" id={errorId} role="alert" style="color: var(--destructive); margin: 0">{errorText}</p>{/if}
        <Button class="primary" type="submit" disabled={busy || !options.passwordEnabled}>{t("signIn")}</Button>
        {#if options.social.length > 0}
          <div class="stack" data-social-login style="gap: 8px">
            <p class="muted" style="margin: 0; text-align: center">{t("socialOr")}</p>
            {#each options.social as p (p.name)}
              <Button type="button" data-social-provider={p.name} disabled={busy} onclick={() => onredirect(ctrl.socialLoginUrl(p.name))}>
                {socialText("socialSignInWith", p.label)}
              </Button>
            {/each}
          </div>
        {/if}
        {#if options.supportsReset && options.passwordEnabled}
          <button type="button" class="link" onclick={() => ctrl.setView("forgot")}>
            {t("forgotPassword")}
          </button>
        {/if}
      </div>
    </Form>
  {/if}
</div>
