<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import { api, ApiError, base, displayedTenantId, staleNoticeKey } from "../lib/api";
  import { app, t, toast } from "../lib/state.svelte";

  type UploadItem = { digest: string; name: string; mime: string; image: boolean; size: number; uploadedBy: string; createdAt: string; url: string };
  let items = $state<UploadItem[]>([]);
  let loading = $state(true);
  let busy = $state(false);
  let fileInput: HTMLInputElement | null = null;

  async function load() {
    loading = true;
    try {
      const out = await api("/uploads");
      items = out.uploads ?? [];
    } catch (e) {
      toast(e instanceof ApiError ? e.message : String(e), true);
    } finally {
      loading = false;
    }
  }
  $effect(() => { load(); });

  async function upload(e: Event) {
    const f = (e.currentTarget as HTMLInputElement).files?.[0];
    if (!f) return;
    busy = true;
    try {
      const fd = new FormData();
      fd.append("file", f);
      const res = await fetch(base + "/api/uploads", {
        method: "POST",
        credentials: "same-origin",
        headers: uploadHeaders(),
        body: fd,
      });
      const out = await res.json().catch(() => ({}));
      if (res.status === 409 && out?.error?.code === "tenant_changed") {
        try { sessionStorage.setItem(staleNoticeKey, "tenantChangedReload"); } catch {}
        window.location.reload();
        return;
      }
      if (!res.ok) throw new Error(out?.error?.message ?? res.statusText);
      toast(t("saved"));
      await load();
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), true);
    } finally {
      busy = false;
      if (fileInput) fileInput.value = "";
    }
  }

  async function remove(digest: string) {
    if (!confirm(t("confirmForce"))) return;
    try {
      await api("/uploads/" + digest, { method: "DELETE" });
      toast(t("deleted"));
      await load();
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), true);
    }
  }

  function copyUrl(url: string) {
    navigator.clipboard?.writeText(location.origin + url).then(() => toast(t("copied"))).catch(() => {});
  }

  function fmtSize(n: number) {
    if (n < 1024) return n + " B";
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + " KB";
    return (n / (1024 * 1024)).toFixed(1) + " MB";
  }
  function uploadHeaders(): Record<string, string> {
    const h: Record<string, string> = {};
    if (app.me?.csrf) h["X-CSRF-Token"] = app.me.csrf;
    if (displayedTenantId()) h["X-Adminity-Tenant"] = displayedTenantId();
    return h;
  }

</script>

<div class="page-head">
  <h1>{t("media")}</h1>
  <div class="row">
    <input bind:this={fileInput} type="file" class="sr-only" onchange={upload} />
    <button class="primary" disabled={busy} onclick={() => fileInput?.click()}><Icon name="upload" />{t("uploadFile")}</button>
  </div>
</div>

{#if loading}
  <div class="skeleton"></div>
{:else if items.length === 0}
  <div class="card empty">{t("empty")}</div>
{:else}
  <div class="stats" style="grid-template-columns: repeat(auto-fill, minmax(220px, 1fr))">
    {#each items as item (item.digest)}
      <div class="card">
        <div class="card-body stack" style="gap: 8px">
          {#if item.image}
            <img src={item.url} alt={item.name} style="width: 100%; height: 120px; object-fit: cover; border-radius: var(--radius)" />
          {:else}
            <div style="height: 120px; display: grid; place-items: center; background: var(--muted); border-radius: var(--radius)">
              <Icon name="file-text" />
            </div>
          {/if}
          <strong style="overflow: hidden; text-overflow: ellipsis; white-space: nowrap" title={item.name}>{item.name}</strong>
          <span class="muted" style="font-size: 12px">{item.mime} · {fmtSize(item.size)}</span>
          <div class="row">
            <button class="sm" onclick={() => copyUrl(item.url)}><Icon name="copy" small />{t("copyLink")}</button>
            <div class="spacer"></div>
            <button class="icon ghost sm" aria-label={t("delete")} onclick={() => remove(item.digest)}><Icon name="delete" small /></button>
          </div>
        </div>
      </div>
    {/each}
  </div>
{/if}
