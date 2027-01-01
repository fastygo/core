<script lang="ts">
  import { onMount, untrack } from "svelte";
  import {
    createSocialAccountsController,
    socialErrorTranslationKey,
    type SocialAccountsState,
  } from "../headless";
  import type { AuthClient } from "../client";

  type SocialClient = Pick<AuthClient, "socialStatus" | "connectSocial" | "disconnectSocial">;
  type Controller = ReturnType<typeof createSocialAccountsController>;

  let {
    client,
    controller,
    t,
    search,
    onchange,
    onredirect = (url: string) => window.location.assign(url),
    ondisconnected,
  }: {
    /** Authentication client. Required unless a controller is provided. */
    client?: SocialClient;
    /** Existing controller. When omitted, one is created from client. */
    controller?: Controller;
    /** Label lookup. Receives panel translation keys such as socialTitle. */
    t: (key: string) => string;
    /** Query string containing socialError or socialLinked. Defaults to the current location. */
    search?: string;
    onchange?: (provider: string) => void;
    /** Browser navigation to the provider URL returned by connect. */
    onredirect?: (url: string) => void;
    /** Host refresh after a successful disconnect. */
    ondisconnected?: () => void | Promise<void>;
  } = $props();

  const text = (key: string, provider = "") => t(key).replace("{provider}", provider);

  const ctrl = untrack(() =>
    controller ??
    createSocialAccountsController(client!, {
      search: search ?? (typeof window !== "undefined" ? window.location.search : ""),
      onChange: (provider) => onchange?.(provider),
      onDisconnected: () => ondisconnected?.(),
    }));

  let state = $state<SocialAccountsState>(ctrl.getState());
  $effect(() => ctrl.subscribe((next) => (state = next)));

  onMount(() => {
    void ctrl.load();
  });

  const busy = $derived(state.status === "submitting");
  const shownError = $derived.by(() => {
    if (state.status !== "error" || !state.error) return "";
    const key = socialErrorTranslationKey(state.error);
    return key ? t(key) : state.error.message;
  });
  const errorId = "social-accounts-error";

  async function connect(name: string) {
    const url = await ctrl.connect(name);
    if (url) onredirect(url);
  }
</script>

{#if state.account && (state.account.providers.length > 0 || state.account.linked || shownError)}
  <section class="card" data-social-accounts style="margin-top: 16px">
    <div class="card-body stack">
      <h2 style="margin: 0">{text("socialTitle")}</h2>
      {#if shownError}<p class="error" id={errorId} role="alert" style="color: var(--destructive); margin: 0">{shownError}</p>{/if}
      {#if state.notice}<p class="muted" role="status" style="margin: 0">{text(state.notice)}</p>{/if}
      {#if state.account.linked}
        <div class="row" style="gap: 12px; align-items: center; flex-wrap: wrap">
          <strong data-social-linked={state.account.linked}>{text("socialConnected", state.account.label || state.account.linked)}</strong>
          <button type="button" data-social-disconnect disabled={busy} aria-describedby={shownError ? errorId : undefined} onclick={() => ctrl.disconnect()}>{text("socialDisconnect")}</button>
        </div>
      {:else}
        <p class="muted" style="margin: 0" data-social-linked="">{text("socialNone")}</p>
        <div class="row" style="gap: 8px; flex-wrap: wrap">
          {#each state.availableProviders as p (p.name)}
            <button type="button" data-social-connect={p.name} disabled={busy} aria-describedby={shownError ? errorId : undefined} onclick={() => connect(p.name)}>{text("socialConnect", p.label)}</button>
          {/each}
        </div>
      {/if}
    </div>
  </section>
{/if}
