<script lang="ts">
  import { api } from "../lib/api";
  import { app, t, loadMeta } from "../lib/state.svelte";

  let { timeoutSeconds }: { timeoutSeconds?: number } = $props();
  let warning = $state(false);
  let remaining = $state(60);
  let lastActivity = Date.now();
  let lastSync = Date.now();

  const totalMs = $derived(Math.max(10, timeoutSeconds ?? app.idleTimeoutSeconds ?? 1800) * 1000);
  const warnMs = $derived(Math.min(60_000, Math.max(5_000, Math.floor(totalMs / 5))));

  function bump() {
    if (warning) return;
    lastActivity = Date.now();
  }

  async function stay() {
    warning = false;
    lastActivity = Date.now();
    lastSync = Date.now();
    try {
      await api("/auth/me");
    } catch {}
  }

  async function signOut() {
    warning = false;
    try {
      await api("/auth/logout", { method: "POST" });
    } catch {}
    await loadMeta();
  }

  $effect(() => {
    const events: (keyof WindowEventMap)[] = ["pointerdown", "keydown", "touchstart"];
    for (const ev of events) window.addEventListener(ev, bump, { passive: true });
    const id = setInterval(() => {
      const idle = Date.now() - lastActivity;
      const left = totalMs - idle;
      const syncEvery = Math.min(60_000, totalMs / 3);
      if (!warning && left > 0 && lastActivity > lastSync && Date.now() - lastSync >= syncEvery) {
        lastSync = Date.now();
        api("/auth/me")
          .then(() => {})
          .catch(() => {});
      }
      if (left <= 0) {
        void signOut();
      } else if (left <= warnMs) {
        warning = true;
        remaining = Math.max(1, Math.ceil(left / 1000));
      }
    }, 1000);
    return () => {
      clearInterval(id);
      for (const ev of events) window.removeEventListener(ev, bump);
    };
  });
</script>

{#if warning}
  <div class="idle-backdrop" role="dialog" aria-modal="true" aria-label={t("idleTitle")}>
    <div class="card idle-card">
      <h2>{t("idleTitle")}</h2>
      <p class="muted">{t("idleBody")} {remaining}s</p>
      <div class="row" style="justify-content: flex-end; gap: 8px; margin-top: 12px">
        <button type="button" class="ghost" onclick={signOut}>{t("signOut")}</button>
        <button type="button" class="primary" onclick={stay}>{t("staySignedIn")}</button>
      </div>
    </div>
  </div>
{/if}

<style>
  .idle-backdrop {
    position: fixed;
    inset: 0;
    z-index: 90;
    display: grid;
    place-items: center;
    background: color-mix(in srgb, var(--fg) 32%, transparent);
  }
  .idle-card {
    max-width: 380px;
    width: calc(100% - 32px);
  }
</style>
