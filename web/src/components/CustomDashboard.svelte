<script lang="ts">
  import { api } from "../lib/api";
  import { app } from "../lib/state.svelte";

  let { id }: { id: string } = $props();
  let dash = $state<any>(null);
  let data = $state<Record<string, any>>({});
  let error = $state("");

  $effect(() => {
    const did = id;
    (async () => {
      error = "";
      try {
        const out = await api("/dashboards");
        dash = (out.dashboards ?? []).find((d: any) => d.id === did) ?? null;
        const next: Record<string, any> = {};
        for (const w of dash?.widgets ?? []) {
          next[w.id] = await api("/dashboards/" + did + "/widgets/" + w.id);
        }
        data = next;
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    })();
  });
  const max = (buckets: any[]) => Math.max(1, ...buckets.map((b) => Math.abs(b.value)));
</script>

<div class="page-head"><h1>{dash?.title ?? id}</h1></div>
{#if error}<div class="card empty" role="alert">{error}</div>{/if}
<div class="stats">
  {#each (dash?.widgets ?? []).filter((w: any) => w.type === "stat") as w}
    <div class="card stat">
      <span class="muted">{w.title}</span>
      <span class="value">{(data[w.id]?.result?.value ?? 0).toLocaleString(app.locale)}</span>
    </div>
  {/each}
</div>
<div class="charts">
  {#each (dash?.widgets ?? []).filter((w: any) => w.type !== "stat") as w}
    <section class="card">
      <div class="card-head"><h2>{w.title}</h2></div>
      {#if w.type === "table"}
        <div class="table-wrap">
          <table class="data">
            <tbody>
              {#each data[w.id]?.rows ?? [] as row}
                <tr>{#each w.columns ?? [] as c}<td>{row.data[c] ?? ""}</td>{/each}</tr>
              {/each}
            </tbody>
          </table>
        </div>
      {:else}
        <div class="card-body stack" style="gap: 8px">
          {#each data[w.id]?.result?.buckets ?? [] as b}
            <div>
              <div class="row"><span>{b.key}</span><span class="muted" style="margin-left: auto">{b.value.toLocaleString(app.locale)}</span></div>
              <div style="height: 8px; background: var(--muted); border-radius: 4px"><div style={"height: 8px; border-radius: 4px; background: var(--chart-2); width: " + (Math.abs(b.value) * 100) / max(data[w.id]?.result?.buckets ?? []) + "%"}></div></div>
            </div>
          {/each}
        </div>
      {/if}
    </section>
  {/each}
</div>
