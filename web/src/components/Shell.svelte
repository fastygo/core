<script lang="ts">
  import type { Snippet } from "svelte";
  import Sidebar from "./Sidebar.svelte";
  import TopBar from "./TopBar.svelte";
  import { TopbarScreen } from "../generated/registry";
  import { generatedScreensEnabled } from "../lib/compose";
  import Palette from "./Palette.svelte";
  import Icon from "../lib/Icon.svelte";
  import { app, t, loadMeta } from "../lib/state.svelte";
  import { api } from "../lib/api";
  import { link, router } from "../lib/router.svelte";

  let { children }: { children: Snippet } = $props();
  let sheet = $state<HTMLDialogElement | null>(null);
  let palette = $state(false);
  let menuOpen = $state(false);

  function openMenu() {
    sheet?.showModal();
    menuOpen = true;
  }
  $effect(() => {
    const mq = matchMedia("(min-width: 1024px)");
    const onChange = () => {
      if (mq.matches && sheet?.open) sheet.close();
    };
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  });

  function onkey(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      palette = !palette;
    }
  }
  async function leave() {
    await api("/plugins/impersonate/leave", { method: "POST" });
    await loadMeta();
  }
</script>

<svelte:window onkeydown={onkey} />

<div class="shell" use:link>
  <aside class="sidebar"><Sidebar /></aside>
  <div class="main">
    {#if app.me?.impersonator}
      <div class="banner" role="status">
        <span>{t("impersonating")} {app.me.user.username}</span>
        <button class="sm" onclick={leave}>{t("leaveImpersonation")}</button>
      </div>
    {/if}
    {#if generatedScreensEnabled(router.search)}
      <TopbarScreen onmenu={openMenu} menuOpen={menuOpen} onsearch={() => (palette = true)} />
    {:else}
      <TopBar onmenu={openMenu} menuOpen={menuOpen} onsearch={() => (palette = true)} />
    {/if}
    <main class="content">{@render children()}</main>
  </div>
</div>

<dialog class="sheet" id="nav-sheet" bind:this={sheet} aria-label={t("menu")} onclose={() => (menuOpen = false)} onclick={(e) => { if (e.target === sheet) sheet?.close(); }}>
  <div class="row" style="justify-content: flex-end">
    <button class="icon ghost" aria-label={t("close")} onclick={() => sheet?.close()}><Icon name="close" /></button>
  </div>
  <Sidebar onnavigate={() => sheet?.close()} />
</dialog>

{#if palette}
  <Palette onclose={() => (palette = false)} />
{/if}

<div class="toasts" aria-live="polite">
  {#each app.toasts as x (x.id)}
    <div class={["toast", { error: x.error }]}>{x.text}</div>
  {/each}
</div>
