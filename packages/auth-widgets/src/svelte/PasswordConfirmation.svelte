<script lang="ts">
  import { onMount, untrack, type Component } from "svelte";
  import {
    createPasswordConfirmationController,
    type PasswordConfirmationState,
  } from "../headless";
  import type { AuthClient } from "../client";

  type Controller = ReturnType<typeof createPasswordConfirmationController>;

  let {
    client,
    controller,
    t,
    dialog: Dialog,
    registerPrompt,
  }: {
    client?: Pick<AuthClient, "confirmPassword">;
    controller?: Controller;
    t: (key: string) => string;
    /** Modal dialog component with the panel Dialog contract. */
    dialog: Component<any>;
    /** Registers the prompt used by the host API client. Return a cleanup function. */
    registerPrompt?: (prompt: () => Promise<boolean>) => void | (() => void);
  } = $props();

  const ctrl = untrack(() => controller ?? createPasswordConfirmationController(client!));

  let model = $state<PasswordConfirmationState>(ctrl.getState());
  $effect(() => ctrl.subscribe((next) => (model = next)));

  let password = $state("");

  $effect(() => {
    if (!model.open) password = "";
  });

  onMount(() => {
    const cleanup = registerPrompt?.(ctrl.prompt);
    return () => {
      ctrl.dispose();
      if (typeof cleanup === "function") cleanup();
    };
  });

  const busy = $derived(model.status === "submitting");
  const error = $derived(model.errorTranslationKey ? t(model.errorTranslationKey) : "");
  const errorId = "password-confirmation-error";

  async function submit(e?: SubmitEvent) {
    e?.preventDefault();
    await ctrl.submit({ password });
    if (ctrl.getState().status === "error") password = "";
  }
</script>

<Dialog open={model.open} label={t("confirmPassword")} onclose={() => ctrl.cancel()}>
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
      aria-describedby={error ? errorId : undefined}
    />
    {#if error}<span class="error" id={errorId} role="alert">{error}</span>{/if}
  </form>
  {#snippet footer()}
    <button type="button" class="ghost" onclick={() => ctrl.cancel()}>{t("cancel")}</button>
    <button type="submit" form="password-confirmation-form" class="primary" disabled={busy || !password}>{t("confirmPassword")}</button>
  {/snippet}
</Dialog>
