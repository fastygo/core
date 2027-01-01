<script lang="ts">
  import { untrack } from "svelte";
  import { createSecuritySettingsController, type SecurityAction, type SecuritySettingsState } from "../security-settings";
  import type { AuthClient } from "../client";

  type Controller = ReturnType<typeof createSecuritySettingsController>;

  let {
    client,
    controller,
    t,
    twoFactorEnabled = false,
    onsuccess,
    onerror,
  }: {
    /** Authentication client. Required unless a controller is provided. */
    client?: Pick<AuthClient, "enableTwoFactor" | "confirmTwoFactor" | "disableTwoFactor" | "regenerateRecoveryCodes">;
    /** Existing security settings controller, shared with the other security widgets. */
    controller?: Controller;
    t: (key: string) => string;
    /** Initial two-factor state, used only when this widget creates the controller. */
    twoFactorEnabled?: boolean;
    onsuccess?: (action: SecurityAction) => void;
    onerror?: (error: { code: string; message: string }, action: SecurityAction) => void;
  } = $props();

  const ctrl = untrack(() => controller ?? createSecuritySettingsController(client as AuthClient, { twoFactorEnabled }));
  let model = $state<SecuritySettingsState>(ctrl.getState());
  $effect(() => ctrl.subscribe((next) => (model = next)));

  let code = $state("");
  let copied = $state(false);

  const section = $derived(model.sections.twoFactor);
  const busy = $derived(section.status === "submitting");
  const errorText = $derived(section.status === "error" && section.error ? section.error.message : "");
  const errorId = "two-factor-settings-error";

  async function run(action: SecurityAction, work: () => Promise<boolean>) {
    const ok = await work();
    const after = ctrl.getState().sections.twoFactor;
    if (ok) onsuccess?.(action);
    else if (after.error) onerror?.(after.error, action);
    return ok;
  }

  async function confirm(e: SubmitEvent) {
    e.preventDefault();
    const value = code;
    if (await run("confirmTwoFactor", () => ctrl.confirmTwoFactor({ code: value }))) code = "";
  }

  async function copyCodes() {
    try {
      await navigator.clipboard.writeText(model.recoveryCodes.join("\n"));
      copied = true;
      setTimeout(() => { copied = false; }, 2000);
    } catch {}
  }
</script>

<section class="card" style="margin-top: 16px" data-profile-2fa>
  <div class="card-body stack">
    <h2 style="margin: 0; font-size: 16px">{t("twoFactorTitle")}</h2>
    {#if model.twoFactorEnabled}
      <p class="muted" style="margin: 0">{t("twoFactorEnabled")}</p>
      <div class="row" style="gap: 8px; flex-wrap: wrap">
        <button type="button" disabled={busy} aria-describedby={errorText ? errorId : undefined} onclick={() => run("regenerateRecoveryCodes", () => ctrl.regenerateRecoveryCodes())}>{t("regenerateRecoveryCodes")}</button>
        <button type="button" class="danger" disabled={busy} aria-describedby={errorText ? errorId : undefined} onclick={() => run("disableTwoFactor", () => ctrl.disableTwoFactor())}>{t("disableTwoFactor")}</button>
      </div>
    {:else if model.setup}
      <p class="muted" style="margin: 0">{t("twoFactorScanHint")}</p>
      <div class="row" style="gap: 16px; align-items: center; flex-wrap: wrap">
        <div style="background: #fff; padding: 8px; border-radius: 6px; width: 176px; height: 176px">{@html model.setup.qrSvg}</div>
        <div class="stack" style="gap: 8px">
          <span class="muted">{t("twoFactorManualSecret")}</span>
          <code data-two-factor-secret>{model.setup.secret}</code>
        </div>
      </div>
      <form class="row" style="gap: 8px; align-items: flex-end" onsubmit={confirm}>
        <div class="field">
          <label for="prof-tf-code">{t("twoFactorCode")}</label>
          <input id="prof-tf-code" autocomplete="one-time-code" value={code} oninput={(e: Event & { currentTarget: HTMLInputElement }) => (code = e.currentTarget.value)} required aria-invalid={errorText ? "true" : undefined} aria-describedby={errorText ? errorId : undefined} />
        </div>
        <button class="primary" type="submit" disabled={busy}>{t("confirmTwoFactor")}</button>
      </form>
    {:else}
      <p class="muted" style="margin: 0">{t("twoFactorDisabled")}</p>
      <div>
        <button class="primary" type="button" disabled={busy} aria-describedby={errorText ? errorId : undefined} onclick={() => run("enableTwoFactor", () => ctrl.enableTwoFactor())}>{t("enableTwoFactor")}</button>
      </div>
    {/if}

    {#if errorText}<p class="error" id={errorId} role="alert" style="color: var(--destructive); margin: 0">{errorText}</p>{/if}

    {#if model.recoveryCodes.length}
      <div class="stack" style="margin-top: 8px; gap: 8px" data-recovery-codes>
        <strong>{t("recoveryCodesTitle")}</strong>
        <p class="muted" style="margin: 0">{t("recoveryCodesHint")}</p>
        <pre style="margin: 0; padding: 12px; border-radius: 6px; background: var(--surface-2, #f4f4f5)">{model.recoveryCodes.join("\n")}</pre>
        <div>
          <button type="button" onclick={copyCodes}>{copied ? t("copied") : t("copyCodes")}</button>
        </div>
      </div>
    {/if}
  </div>
</section>
