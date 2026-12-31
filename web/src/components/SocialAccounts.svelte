<script lang="ts">
  import { api } from "../lib/api";
  import { loadMeta } from "../lib/state.svelte";
  import { socialError, socialException, socialText, type SocialStatus } from "../lib/social";

  let { onchange }: { onchange?: (provider: string) => void } = $props();

  let status = $state.raw<SocialStatus | null>(null);
  let busy = $state(false);
  const query = new URLSearchParams(window.location.search);
  const initialError = query.get("socialError");
  let errorCode = $state(initialError ?? "");
  let error = $state("");
  let notice = $state(query.get("socialLinked") === "1" ? "socialLinkSuccess" : "");

  $effect(() => {
    let active = true;
    api<SocialStatus>("/profile/social")
      .then((out) => { if (active) status = out; })
      .catch((e) => { if (active) error = socialException(e); });
    return () => { active = false; };
  });

  const available = $derived(status && !status.linked ? status.providers : []);
  const shownError = $derived(error || (errorCode ? socialError(errorCode) : ""));

  function clear() {
    error = "";
    errorCode = "";
    notice = "";
  }

  async function connect(name: string) {
    busy = true;
    clear();
    try {
      const out = await api<{ url: string }>("/profile/social/" + encodeURIComponent(name) + "/connect", { method: "POST" });
      window.location.assign(out.url);
    } catch (e) {
      error = socialException(e);
    } finally {
      busy = false;
    }
  }

  async function disconnect() {
    busy = true;
    clear();
    try {
      await api("/profile/social/disconnect", { method: "POST" });
      if (status) status = { ...status, linked: "", label: "" };
      onchange?.("local");
      notice = "socialUnlinkSuccess";
      try { await loadMeta(); } catch {}
    } catch (e) {
      error = socialException(e);
    } finally {
      busy = false;
    }
  }
</script>

{#if status && (status.providers.length > 0 || status.linked || shownError)}
  <section class="card" data-social-accounts style="margin-top: 16px">
    <div class="card-body stack">
      <h2 style="margin: 0">{socialText("socialTitle")}</h2>
      {#if shownError}<p class="error" role="alert" style="color: var(--destructive); margin: 0">{shownError}</p>{/if}
      {#if notice}<p class="muted" role="status" style="margin: 0">{socialText(notice)}</p>{/if}
      {#if status.linked}
        <div class="row" style="gap: 12px; align-items: center; flex-wrap: wrap">
          <strong data-social-linked={status.linked}>{socialText("socialConnected", status.label || status.linked)}</strong>
          <button type="button" data-social-disconnect disabled={busy} onclick={disconnect}>{socialText("socialDisconnect")}</button>
        </div>
      {:else}
        <p class="muted" style="margin: 0" data-social-linked="">{socialText("socialNone")}</p>
        <div class="row" style="gap: 8px; flex-wrap: wrap">
          {#each available as p (p.name)}
            <button type="button" data-social-connect={p.name} disabled={busy} onclick={() => connect(p.name)}>{socialText("socialConnect", p.label)}</button>
          {/each}
        </div>
      {/if}
    </div>
  </section>
{/if}
