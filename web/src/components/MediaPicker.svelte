<script lang="ts">
  // Media library picker for the EditorY image dialog. Lists only the active tenant's uploads
  // (GET /api/uploads is tenant-scoped on the server) and returns the selected URL and alt text.
  import Dialog from "./Dialog.svelte";
  import { api, base } from "../lib/api";
  import { t } from "../lib/state.svelte";

  export type MediaChoice = { src: string; alt: string };
  type Item = { digest: string; name: string; mime: string; image: boolean; alt: string; url: string };

  let {
    open = false,
    onpick,
    onclose,
  }: { open?: boolean; onpick: (choice: MediaChoice) => void; onclose: () => void } = $props();

  let items = $state<Item[]>([]);
  let query = $state("");
  let error = $state("");
  let loading = $state(false);

  $effect(() => {
    if (!open) return;
    loading = true;
    error = "";
    api("/uploads")
      .then((out) => { items = (out.uploads ?? []).filter((u: Item) => u.image); })
      .catch((e) => { error = String(e?.message ?? e); })
      .finally(() => { loading = false; });
  });

  const shown = $derived(items.filter((i) => !query || (i.name + " " + i.alt).toLowerCase().includes(query.toLowerCase())));
  const srcOf = (i: Item) => i.url || base + "/api/uploads/" + i.digest;
</script>

<Dialog {open} label={t("media.picker")} {onclose}>
  <div class="stack" data-media-picker>
    <label>{t("media.search")} <input type="search" bind:value={query} /></label>
    {#if error}<p role="alert" class="error">{error}</p>{/if}
    {#if loading}<p class="muted">…</p>{/if}
    <ul class="media-picker-grid">
      {#each shown as item (item.digest)}
        <li>
          <button type="button" class="media-picker-item" data-digest={item.digest} onclick={() => onpick({ src: srcOf(item), alt: item.alt || item.name })}>
            <img src={srcOf(item)} alt={item.alt || item.name} loading="lazy" />
            <span>{item.name}</span>
          </button>
        </li>
      {/each}
    </ul>
  </div>
  {#snippet footer()}
    <button type="button" onclick={onclose}>{t("cancel")}</button>
  {/snippet}
</Dialog>
