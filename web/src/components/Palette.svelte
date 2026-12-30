<script lang="ts">
  import Icon from "../lib/Icon.svelte";
  import { api, type Resource } from "../lib/api";
  import { t } from "../lib/state.svelte";
  import { navigate, href } from "../lib/router.svelte";

  let { onclose }: { onclose: () => void } = $props();
  let q = $state("");
  let groups = $state<{ resource: Resource; records: { id: string; label: string }[] }[]>([]);
  let dlg = $state<HTMLDialogElement | null>(null);
  let input = $state<HTMLInputElement | null>(null);
  let timer: ReturnType<typeof setTimeout>;

  $effect(() => {
    dlg?.showModal();
    input?.focus();
  });
  $effect(() => {
    const term = q;
    clearTimeout(timer);
    timer = setTimeout(async () => {
      if (!term.trim()) { groups = []; return; }
      try { groups = (await api("/search?q=" + encodeURIComponent(term))).groups ?? []; } catch { groups = []; }
    }, 150);
  });
  function go(to: string) {
    onclose();
    navigate(to);
  }
</script>

<dialog class="palette" bind:this={dlg} onclose={onclose} aria-label={t("search")}>
  <input bind:this={input} bind:value={q} placeholder={t("searchAll")} aria-label={t("search")} />
  <ul>
    {#each groups as g}
      <li class="group">{g.resource.label}</li>
      <li><a href={href("/r/" + g.resource.dataset + "/" + g.resource.collection)} onclick={(e) => { e.preventDefault(); go("/r/" + g.resource.dataset + "/" + g.resource.collection); }}><Icon name="database" />{g.resource.label}</a></li>
      {#each g.records as rec}
        <li><a href={href("/r/" + g.resource.dataset + "/" + g.resource.collection + "/" + rec.id)} onclick={(e) => { e.preventDefault(); go("/r/" + g.resource.dataset + "/" + g.resource.collection + "/" + rec.id); }}><Icon name="external-link" />{rec.label}</a></li>
      {/each}
    {:else}
      <li class="empty">{q ? t("empty") : t("searchAll")}</li>
    {/each}
  </ul>
</dialog>
