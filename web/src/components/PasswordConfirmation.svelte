<script lang="ts">
  import { onMount } from "svelte";
  import Dialog from "./Dialog.svelte";
  import { api, ApiError, setConfirmationPrompt } from "../lib/api";
  import { t } from "../lib/state.svelte";

  let open = $state(false);
  let password = $state("");
  let error = $state("");
  let busy = $state(false);
  let resolve: ((ok: boolean) => void) | null = null;

  function finish(ok: boolean) {
    const done = resolve;
    resolve = null;
    open = false;
    password = "";
    error = "";
    busy = false;
    done?.(ok);
  }

  onMount(() => {
    const prompt = () =>
      new Promise<boolean>((r) => {
        resolve = r;
        open = true;
      });
    setConfirmationPrompt(prompt);
    return () => {
      finish(false);
      setConfirmationPrompt(null);
    };
  });

  async function submit(e?: SubmitEvent) {
    e?.preventDefault();
    if (busy || !password) return;
    busy = true;
    error = "";
    const current = resolve;
    try {
      await api("/auth/confirm", { method: "POST", json: { password } });
      if (resolve === current) finish(true);
    } catch (err) {
      if (resolve !== current) return;
      password = "";
      busy = false;
      if (err instanceof ApiError && err.status === 429) error = t("confirmPasswordLimited");
      else if (err instanceof ApiError && err.code === "invalid_credentials") error = t("confirmPasswordInvalid");
      else error = t("confirmPasswordFailed");
    }
  }
</script>

<Dialog {open} label={t("confirmPassword")} onclose={() => finish(false)}>
  <form id="password-confirmation-form" class="field" onsubmit={submit} data-password-confirmation>
    <p class="muted">{t("confirmPasswordHint")}</p>
    <label for="password-confirmation-input">{t("password")}</label>
    <input
      id="password-confirmation-input"
      type="password"
      autocomplete="current-password"
      bind:value={password}
      required
      disabled={busy}
      aria-invalid={error ? "true" : undefined}
    />
    {#if error}<span class="error" role="alert">{error}</span>{/if}
  </form>
  {#snippet footer()}
    <button type="button" class="ghost" onclick={() => finish(false)}>{t("cancel")}</button>
    <button type="submit" form="password-confirmation-form" class="primary" disabled={busy || !password}>{t("confirmPassword")}</button>
  {/snippet}
</Dialog>
