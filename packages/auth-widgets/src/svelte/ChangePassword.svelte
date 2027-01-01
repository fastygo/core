<script lang="ts">
  import { untrack, type Snippet } from "svelte";
  import { createSecuritySettingsController, type SecurityAction, type SecuritySettingsState } from "../security-settings";
  import type { AuthClient } from "../client";

  type Controller = ReturnType<typeof createSecuritySettingsController>;

  let {
    client,
    controller,
    t,
    icon,
    onsuccess,
    onerror,
  }: {
    /** Authentication client. Required unless a controller is provided. */
    client?: Pick<AuthClient, "changePassword">;
    /** Existing security settings controller, shared with the other security widgets. */
    controller?: Controller;
    /** Label lookup. Receives panel translation keys such as changePassword. */
    t: (key: string) => string;
    /** Decorative icon rendered before the submit label. */
    icon?: Snippet;
    onsuccess?: (action: SecurityAction) => void;
    /** Called with the section error after a failed change, for host notifications. */
    onerror?: (error: { code: string; message: string }, action: SecurityAction) => void;
  } = $props();

  const ctrl = untrack(() => controller ?? createSecuritySettingsController(client as AuthClient));
  let model = $state<SecuritySettingsState>(ctrl.getState());
  $effect(() => ctrl.subscribe((next) => (model = next)));

  let currentPassword = $state("");
  let newPassword = $state("");
  let confirmPassword = $state("");

  const section = $derived(model.sections.password);
  const busy = $derived(section.status === "submitting");
  const errorText = $derived(
    section.status === "error" && section.error
      ? section.error.code === "passwords_mismatch"
        ? t("passwordsMismatch")
        : section.error.message
      : "",
  );
  const errorId = "change-password-error";

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    const ok = await ctrl.changePassword({ currentPassword, newPassword, confirmPassword });
    const after = ctrl.getState().sections.password;
    if (ok) {
      currentPassword = "";
      newPassword = "";
      confirmPassword = "";
      onsuccess?.("changePassword");
    } else if (after.error) {
      onerror?.(after.error, "changePassword");
    }
  }
</script>

<form class="card" style="margin-top: 16px" onsubmit={submit} data-profile-password>
  <div class="card-body form-grid">
    <div class="field full"><h2 style="margin: 0; font-size: 16px">{t("changePassword")}</h2></div>
    <div class="field full">
      <label for="prof-cur-pw">{t("currentPassword")}</label>
      <input id="prof-cur-pw" type="password" autocomplete="current-password" value={currentPassword} oninput={(e: Event & { currentTarget: HTMLInputElement }) => (currentPassword = e.currentTarget.value)} required aria-invalid={errorText ? "true" : undefined} aria-describedby={errorText ? errorId : undefined} />
    </div>
    <div class="field">
      <label for="prof-new-pw">{t("newPassword")}</label>
      <input id="prof-new-pw" type="password" autocomplete="new-password" value={newPassword} oninput={(e: Event & { currentTarget: HTMLInputElement }) => (newPassword = e.currentTarget.value)} required aria-invalid={errorText ? "true" : undefined} aria-describedby={errorText ? errorId : undefined} />
    </div>
    <div class="field">
      <label for="prof-conf-pw">{t("confirmPassword")}</label>
      <input id="prof-conf-pw" type="password" autocomplete="new-password" value={confirmPassword} oninput={(e: Event & { currentTarget: HTMLInputElement }) => (confirmPassword = e.currentTarget.value)} required aria-invalid={section.fields.confirmPassword || errorText ? "true" : undefined} aria-describedby={errorText ? errorId : undefined} />
    </div>
    {#if errorText}<p class="error full" id={errorId} role="alert" style="color: var(--destructive); margin: 0">{errorText}</p>{/if}
  </div>
  <div class="card-foot">
    <div class="spacer"></div>
    <button class="primary" type="submit" disabled={busy}>{#if icon}{@render icon()}{/if}{t("updatePassword")}</button>
  </div>
</form>
