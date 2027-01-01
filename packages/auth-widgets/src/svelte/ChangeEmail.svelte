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
    email = "",
    onsuccess,
    onerror,
  }: {
    /** Authentication client. Required unless a controller is provided. */
    client?: Pick<AuthClient, "changeEmail">;
    /** Existing security settings controller, shared with the other security widgets. */
    controller?: Controller;
    t: (key: string) => string;
    icon?: Snippet;
    /** Initial value of the new email field, usually the current email. */
    email?: string;
    /** Called with the new email after a successful change. */
    onsuccess?: (email: string) => void;
    onerror?: (error: { code: string; message: string }, action: SecurityAction) => void;
  } = $props();

  const ctrl = untrack(() => controller ?? createSecuritySettingsController(client as AuthClient, { email }));
  let model = $state<SecuritySettingsState>(ctrl.getState());
  $effect(() => ctrl.subscribe((next) => (model = next)));

  let newEmail = $state(untrack(() => email || ctrl.getState().email));
  let currentPassword = $state("");

  const section = $derived(model.sections.email);
  const busy = $derived(section.status === "submitting");
  const errorText = $derived(section.status === "error" && section.error ? section.error.message : "");
  const errorId = "change-email-error";

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    const ok = await ctrl.changeEmail({ currentPassword, email: newEmail });
    const after = ctrl.getState();
    if (ok) {
      newEmail = after.email;
      currentPassword = "";
      onsuccess?.(after.email);
    } else if (after.sections.email.error) {
      onerror?.(after.sections.email.error, "changeEmail");
    }
  }
</script>

<form class="card" style="margin-top: 16px" onsubmit={submit} data-profile-email>
  <div class="card-body form-grid">
    <div class="field full"><h2 style="margin: 0; font-size: 16px">{t("changeEmail")}</h2></div>
    <div class="field">
      <label for="prof-new-email">{t("newEmail")}</label>
      <input id="prof-new-email" type="email" dir="ltr" class="ltr" value={newEmail} oninput={(e: Event & { currentTarget: HTMLInputElement }) => (newEmail = e.currentTarget.value)} required aria-invalid={errorText ? "true" : undefined} aria-describedby={errorText ? errorId : undefined} />
    </div>
    <div class="field">
      <label for="prof-email-pw">{t("currentPassword")}</label>
      <input id="prof-email-pw" type="password" autocomplete="current-password" value={currentPassword} oninput={(e: Event & { currentTarget: HTMLInputElement }) => (currentPassword = e.currentTarget.value)} required aria-invalid={errorText ? "true" : undefined} aria-describedby={errorText ? errorId : undefined} />
    </div>
    {#if errorText}<p class="error full" id={errorId} role="alert" style="color: var(--destructive); margin: 0">{errorText}</p>{/if}
  </div>
  <div class="card-foot">
    <div class="spacer"></div>
    <button class="primary" type="submit" disabled={busy}>{#if icon}{@render icon()}{/if}{t("updateEmail")}</button>
  </div>
</form>
